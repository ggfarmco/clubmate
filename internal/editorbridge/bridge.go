package editorbridge

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/rpc"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	callTimeout  = 20 * time.Second
	pollTimeout  = 35 * time.Second
	drainTimeout = 10 * time.Second
	retryFirst   = 200 * time.Millisecond
	retryLast    = 5 * time.Second
	steadyAfter  = 5 * time.Second
)

var (
	errLinkLost    = errors.New("Clubmate restarted; try once more")
	errNotStarted  = errors.New("send initialize first")
	errStartedOnce = errors.New("initialize was sent already")
)

type Core interface {
	Run(ctx context.Context, command string, args, result any) error
	Close() error
}

type Dial func(ctx context.Context) (Core, error)

type bridge struct {
	dial    Dial
	session string
	mu      sync.Mutex
	started *jsonrpc2.ID
	ready   bool
	now     present
	queue   []report
	wake    chan struct{}
}

type report struct {
	link    string
	command string
	args    func(link string) any
	done    func(err error)
}

func Serve(ctx context.Context, stdio io.ReadWriteCloser, session string, dial Dial) {
	b := &bridge{dial: dial, session: session, wake: make(chan struct{}, 1)}
	stream := jsonrpc2.NewBufferedStream(stdio, jsonrpc2.VSCodeObjectCodec{})
	conn := jsonrpc2.NewConn(ctx, stream, b, jsonrpc2.SetLogger(log.New(os.Stderr, "clubmate editor: ", 0)))
	b.run(conn)
}

func (b *bridge) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	params := json.RawMessage("{}")
	if req.Params != nil {
		params = *req.Params
	}
	if req.Notif {
		b.reported(req.Method, params)
		return
	}
	var err error
	switch req.Method {
	case "initialize":
		err = b.initialize(req.ID, params)
	case contract.EditorReviewSend:
		err = b.asked(conn, req.ID, req.Method, params)
	default:
		err = &jsonrpc2.Error{Code: jsonrpc2.CodeMethodNotFound, Message: "unknown method " + req.Method}
	}
	if err != nil {
		answer(conn, req.ID, nil, err)
	}
}

func (b *bridge) run(conn *jsonrpc2.Conn) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := conn.DisconnectNotify()
	go func() {
		<-ended
		b.signal()
		time.AfterFunc(drainTimeout, cancel)
	}()
	wait := retryFirst
	for {
		for !b.waiting() {
			wait = retryFirst
			select {
			case <-ended:
				return
			case <-b.wake:
			}
		}
		began := time.Now()
		err := b.connect(ctx, conn)
		if err == nil || (isDone(ended) && !b.isReady()) {
			return
		}
		if !b.waiting() {
			continue
		}
		if time.Since(began) > steadyAfter {
			wait = retryFirst
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, retryLast)
	}
}

func (b *bridge) connect(ctx context.Context, conn *jsonrpc2.Conn) error {
	dialing, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	core, err := b.dial(dialing)
	if err != nil {
		b.snapshot()
		return err
	}
	defer core.Close()
	var opened contract.EditorLinkOpened
	if err := call(ctx, core, cmdid.EditorsLinkOpen, b.snapshot(), &opened); err != nil {
		b.refuse(conn, err)
		return err
	}
	b.accept(conn, opened)
	return b.serve(ctx, conn, core, opened.Link)
}

func (b *bridge) serve(ctx context.Context, conn *jsonrpc2.Conn, core Core, link string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lost := make(chan error, 1)
	go func() { lost <- b.poll(ctx, conn, core, link) }()
	for {
		if r, ok := b.next(); ok {
			if err := r.send(ctx, core, link); err != nil {
				return err
			}
			continue
		}
		if isDone(conn.DisconnectNotify()) {
			return b.close(ctx, core, link)
		}
		select {
		case <-b.wake:
		case err := <-lost:
			return err
		}
	}
}

func (b *bridge) poll(ctx context.Context, conn *jsonrpc2.Conn, core Core, link string) error {
	var after int64
	for {
		var got contract.EditorLinkRequests
		waiting, cancel := context.WithTimeout(ctx, pollTimeout)
		err := core.Run(waiting, cmdid.EditorsLinkNext, contract.EditorLinkNext{Link: link, After: after}, &got)
		cancel()
		if err != nil {
			return err
		}
		for _, r := range got.Requests {
			after = max(after, r.ID)
			b.forward(ctx, conn, link, r)
		}
	}
}

func (b *bridge) forward(ctx context.Context, conn *jsonrpc2.Conn, link string, r contract.EditorRequest) {
	if r.Notification {
		_ = conn.Notify(ctx, r.Method, r.Params)
		return
	}
	pending, err := conn.DispatchCall(ctx, r.Method, r.Params)
	if err != nil {
		return
	}
	go func() {
		var result json.RawMessage
		err := pending.Wait(ctx, &result)
		if ctx.Err() != nil || errors.Is(err, jsonrpc2.ErrClosed) {
			return
		}
		back := contract.EditorLinkReply{Link: link, ID: r.ID, Result: result}
		if refused, ok := errors.AsType[*jsonrpc2.Error](err); ok {
			back.Error = &contract.EditorError{Code: int(refused.Code), Message: cmp.Or(refused.Message, "it failed")}
		} else if err != nil {
			back.Error = &contract.EditorError{Code: jsonrpc2.CodeInternalError, Message: err.Error()}
		}
		b.push(report{link: link, command: cmdid.EditorsLinkReply, args: func(string) any { return back }})
	}()
}

func (b *bridge) close(ctx context.Context, core Core, link string) error {
	return call(ctx, core, cmdid.EditorsLinkClose, contract.EditorLinkClose{Link: link}, nil)
}

func (b *bridge) initialize(id jsonrpc2.ID, params json.RawMessage) error {
	var open contract.EditorLinkOpen
	if err := json.Unmarshal(params, &open); err != nil {
		return invalid(err)
	}
	if err := checkRoots(open.Roots); err != nil {
		return invalid(err)
	}
	open.Session = b.session
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ready || b.started != nil {
		return &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidRequest, Message: errStartedOnce.Error()}
	}
	open.Instance = cmp.Or(open.Instance, rand.Text())
	b.started, b.now = &id, present{open: open}
	b.signal()
	return nil
}

func (b *bridge) reported(method string, params json.RawMessage) {
	if !reported(method) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started == nil && !b.ready {
		return
	}
	if err := b.now.apply(method, params); err != nil {
		fmt.Fprintln(os.Stderr, "clubmate editor:", err)
		return
	}
	b.queue = append(b.queue, notify(method, params, nil))
	b.signal()
}

func (b *bridge) asked(conn *jsonrpc2.Conn, id jsonrpc2.ID, method string, params json.RawMessage) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ready {
		return &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidRequest, Message: errNotStarted.Error()}
	}
	b.queue = append(b.queue, notify(method, params, func(err error) { answer(conn, id, struct{}{}, err) }))
	b.signal()
	return nil
}

func (b *bridge) push(r report) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queue = append(b.queue, r)
	b.signal()
}

func (b *bridge) next() (report, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.queue) == 0 {
		return report{}, false
	}
	r := b.queue[0]
	b.queue = b.queue[1:]
	return r, true
}

func (b *bridge) snapshot() contract.EditorLinkOpen {
	b.mu.Lock()
	dropped := b.queue
	b.queue = nil
	open := b.now.open
	b.mu.Unlock()
	for _, r := range dropped {
		r.finish(errLinkLost)
	}
	return open
}

func (b *bridge) accept(conn *jsonrpc2.Conn, opened contract.EditorLinkOpened) {
	b.mu.Lock()
	id := b.started
	b.started, b.ready = nil, true
	b.mu.Unlock()
	if id == nil {
		return
	}
	answer(conn, *id, map[string]any{"protocol": contract.EditorProtocol, "app": opened.App, "nrev": opened.Nrev}, nil)
}

func (b *bridge) refuse(conn *jsonrpc2.Conn, err error) {
	message, refused := rpc.Refusal(err)
	if !refused {
		return
	}
	b.mu.Lock()
	id := b.started
	b.started = nil
	b.mu.Unlock()
	if id != nil {
		answer(conn, *id, nil, errors.New(message))
	}
}

func (b *bridge) waiting() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready || b.started != nil
}

func (b *bridge) isReady() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready
}

func (b *bridge) signal() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (r report) send(ctx context.Context, core Core, link string) error {
	if r.link != "" && r.link != link {
		return nil
	}
	err := call(ctx, core, r.command, r.args(link), nil)
	message, refused := rpc.Refusal(err)
	if refused && message != contract.UnknownEditorLink {
		r.finish(errors.New(message))
		return nil
	}
	if err != nil {
		r.finish(errLinkLost)
		return err
	}
	r.finish(nil)
	return nil
}

func (r report) finish(err error) {
	if r.done != nil {
		r.done(err)
		return
	}
	if err != nil && !errors.Is(err, errLinkLost) {
		fmt.Fprintln(os.Stderr, "clubmate editor:", err)
	}
}

func notify(method string, params json.RawMessage, done func(error)) report {
	return report{command: cmdid.EditorsLinkNotify, done: done, args: func(link string) any {
		return contract.EditorLinkNotify{Link: link, Method: method, Params: params}
	}}
}

func call(ctx context.Context, core Core, command string, args, result any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return core.Run(ctx, command, args, result)
}

func answer(conn *jsonrpc2.Conn, id jsonrpc2.ID, result any, err error) {
	ctx := context.Background()
	if err == nil {
		_ = conn.Reply(ctx, id, result)
		return
	}
	refused, ok := errors.AsType[*jsonrpc2.Error](err)
	if !ok {
		refused = &jsonrpc2.Error{Code: jsonrpc2.CodeInternalError, Message: err.Error()}
	}
	_ = conn.ReplyWithError(ctx, id, refused)
}

func invalid(err error) error {
	return &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams, Message: err.Error()}
}

func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
