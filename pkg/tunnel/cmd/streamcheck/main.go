package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	setupWait   = 10 * time.Second
	quietWait   = 10 * time.Second
	pingEvery   = 5 * time.Second
	commandPace = 100 * time.Millisecond
	retryFirst  = 500 * time.Millisecond
	retryMax    = 8 * time.Second

	signInID    = "sign-in"
	subscribeID = "subscribe"
	pingID      = "ping"
	listID      = "list"

	headerTicket  = "X-Clubmate-Ticket"
	headerChannel = "X-Clubmate-Channel"

	usage = `streamcheck opens the /v2/stream line of a computer as a paired device.

Without -for it signs in and prints the answer. With -for it adds one numbered backlog task
after another and reads workspace.updated of the workspace
while something else renames it 1, 2, 3 …, opens the line again when it is cut, and then
compares the tasks and the events: nothing lost, nothing twice.

`
)

type message struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params busEvent        `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type busEvent struct {
	Event struct {
		Seq     int64 `json:"seq"`
		Payload struct {
			Workspace string `json:"workspace"`
			Info      struct {
				Name string `json:"name"`
			} `json:"info"`
		} `json:"payload"`
	} `json:"event"`
}

type taskList struct {
	Tasks []struct {
		Title string `json:"title"`
	} `json:"tasks"`
}

type check struct {
	o         options
	workspace string
	id        string

	mu    sync.Mutex
	open  map[int]bool
	made  int
	names []string
	seq   int64
	lines int
	lost  []string
	tasks chan taskList
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "streamcheck:", err)
		os.Exit(1)
	}
}

func run() error {
	var o options
	flag.StringVar(&o.mac, "mac", "", "address of the plugin remote, http://host:port")
	flag.StringVar(&o.relay, "relay", "", "address of the relay; the line then goes through it")
	flag.StringVar(&o.ticket, "ticket", "", "relay ticket of the device")
	flag.StringVar(&o.device, "device", "", "id of the paired device")
	flag.StringVar(&o.token, "token", "", "token of the paired device")
	hostKey := flag.String("host-key", "", "key of the computer in base64url; empty asks for it at -mac")
	identity := flag.String("identity", "", "file with the seed of the device key; made when it is missing")
	workspace := flag.String("workspace", "", "workspace for the tasks of -for")
	during := flag.Duration("for", 0, "how long to send and to read")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), usage)
		flag.PrintDefaults()
	}
	flag.Parse()
	ctx := context.Background()
	var err error
	if o.signer, err = deviceKey(*identity); err != nil {
		return err
	}
	if *hostKey == "" {
		o.hostKey, err = askHostKey(ctx, o)
	} else {
		o.hostKey, err = base64.RawURLEncoding.DecodeString(*hostKey)
	}
	if err != nil {
		return err
	}
	if *during == 0 {
		return signIn(ctx, o)
	}
	c := &check{o: o, workspace: *workspace, id: rand.Text(), open: map[int]bool{}, tasks: make(chan taskList, 1)}
	return c.run(ctx, *during)
}

func deviceKey(path string) (ed25519.PrivateKey, error) {
	seed := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(seed)
	if path != "" {
		kept, err := os.ReadFile(path)
		switch {
		case err == nil && len(kept) == ed25519.SeedSize:
			seed = kept
		case err == nil:
			return nil, fmt.Errorf("%s is not a seed of %d bytes", path, ed25519.SeedSize)
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		default:
			if err := os.WriteFile(path, seed, 0o600); err != nil {
				return nil, err
			}
		}
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func request(id, method string, params any) []byte {
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return append(raw, '\n')
}

func signInCall() []byte {
	return request(signInID, contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Build: "streamcheck", Protocol: contract.ClientProtocol, Caps: []string{}}})
}

func signIn(ctx context.Context, o options) error {
	ctx, cancel := context.WithTimeout(ctx, setupWait)
	defer cancel()
	l, err := openLine(ctx, o)
	if err != nil {
		return err
	}
	defer l.close()
	if err := l.send(signInCall()); err != nil {
		return err
	}
	var m message
	if err := json.NewDecoder(&lineReader{recv: l.recv}).Decode(&m); err != nil {
		return err
	}
	if m.Error != nil {
		return errors.New(string(m.Error))
	}
	fmt.Println(string(m.Result))
	return nil
}

type lineReader struct {
	recv func() ([]byte, error)
	rest []byte
}

func (r *lineReader) Read(p []byte) (int, error) {
	for len(r.rest) == 0 {
		var err error
		if r.rest, err = r.recv(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

func (c *check) run(ctx context.Context, during time.Duration) error {
	started := time.Now()
	until := started.Add(during)
	for pause := retryFirst; ; pause = min(2*pause, retryMax) {
		opened := time.Now()
		err := c.line(ctx, until)
		if err == nil {
			break
		}
		fmt.Printf("%s line ended: %v\n", time.Since(started).Round(time.Second), err)
		if time.Since(until) > 2*time.Minute {
			return errors.New("the line did not come back")
		}
		if time.Since(opened) > setupWait {
			pause = retryFirst
		}
		time.Sleep(pause)
	}
	return c.report(<-c.tasks)
}

func (c *check) line(ctx context.Context, until time.Time) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	setup := time.AfterFunc(setupWait, func() { cancel(errors.New("no line in time")) })
	l, err := openLine(ctx, c.o)
	setup.Stop()
	if err != nil {
		return err
	}
	defer l.close()
	stop := context.AfterFunc(ctx, l.close)
	defer stop()
	out := make(chan []byte, 1024)
	go c.write(ctx, cancel, l, until, out)
	quiet := time.AfterFunc(quietWait, func() { cancel(errors.New("no answer to a ping")) })
	defer quiet.Stop()
	dec := json.NewDecoder(&lineReader{recv: l.recv})
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
			return err
		}
		quiet.Reset(quietWait)
		if done := c.take(m); done {
			return nil
		}
	}
}

func (c *check) write(ctx context.Context, cancel context.CancelCauseFunc, l *line, until time.Time, out chan []byte) {
	first := c.opening()
	pace, ping := time.NewTicker(commandPace), time.NewTicker(pingEvery)
	defer pace.Stop()
	defer ping.Stop()
	go func() {
		for listed := false; ; {
			select {
			case <-ctx.Done():
				return
			case <-ping.C:
				out <- request(pingID, "core.ping", struct{}{})
			case <-pace.C:
				switch {
				case time.Now().Before(until):
					out <- c.next()
				case !listed && c.settled():
					listed = true
					out <- request(listID, "command.run", map[string]any{"id": cmdid.BacklogList, "workspaceId": c.workspace, "args": map[string]any{}})
				}
			}
		}
	}()
	for body := first; ; {
		if err := l.send(body); err != nil {
			cancel(fmt.Errorf("send: %w", err))
			return
		}
		select {
		case <-ctx.Done():
			return
		case body = <-out:
		}
		for more := true; more; {
			select {
			case next := <-out:
				body = append(body, next...)
			default:
				more = false
			}
		}
	}
}

func (c *check) opening() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines++
	batch := [][]byte{signInCall()}
	params := map[string]any{"pattern": contract.TopicWorkspaceUpdated}
	if c.seq > 0 {
		params["after"] = c.seq
	}
	batch = append(batch, request(subscribeID, "bus.subscribe", params))
	for n := range c.made {
		if c.open[n] {
			batch = append(batch, c.add(n))
		}
	}
	return bytes.Join(batch, nil)
}

func (c *check) next() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.made
	c.made++
	c.open[n] = true
	return c.add(n)
}

func (c *check) add(n int) []byte {
	name := strconv.Itoa(n)
	return request(name, "command.run", map[string]any{"id": cmdid.BacklogAdd, "workspaceId": c.workspace, "requestId": "check-" + c.id + "-" + name, "args": map[string]any{"title": "check " + name}})
}

func (c *check) settled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.open) == 0
}

func (c *check) take(m message) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.Method == "bus.event" {
		c.seq = max(c.seq, m.Params.Event.Seq)
		if p := m.Params.Event.Payload; p.Workspace == c.workspace {
			c.names = append(c.names, p.Info.Name)
		}
		return false
	}
	id := m.ID
	if m.Error != nil {
		c.lost = append(c.lost, id+" "+string(m.Error))
	}
	if n, err := strconv.Atoi(id); err == nil {
		delete(c.open, n)
	}
	if id != listID {
		return false
	}
	var list taskList
	_ = json.Unmarshal(m.Result, &list)
	c.tasks <- list
	return true
}

func (c *check) report(list taskList) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	times := map[string]int{}
	for _, t := range list.Tasks {
		times[t.Title]++
	}
	missing, twice := 0, 0
	for n := range c.made {
		switch got := times["check "+strconv.Itoa(n)]; {
		case got == 0:
			missing++
		case got > 1:
			twice++
		}
	}
	got := numbers(c.names)
	gaps, repeats := numbered(got)
	fmt.Printf("lines %d\nup: %d requests, %d missing, %d twice, %d errors\ndown: %d events, %d missing, %d twice or out of order, %d to %d\n", c.lines, c.made, missing, twice, len(c.lost), len(got), gaps, repeats, slices.Min(append(got, math.MaxInt32)), slices.Max(append(got, 0)))
	for _, why := range c.lost[:min(len(c.lost), 5)] {
		fmt.Println("error:", why)
	}
	if missing+twice+gaps+repeats+len(c.lost) > 0 || c.made == 0 || len(got) == 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func numbers(names []string) []int {
	var got []int
	for _, name := range names {
		if n, err := strconv.Atoi(name); err == nil {
			got = append(got, n)
		}
	}
	return got
}

func numbered(got []int) (gaps, repeats int) {
	for i := 1; i < len(got); i++ {
		switch {
		case got[i] <= got[i-1]:
			repeats++
		case got[i] > got[i-1]+1:
			gaps += got[i] - got[i-1] - 1
		}
	}
	return gaps, repeats
}
