package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
)

const (
	callTimeout  = 5 * time.Second
	largeTimeout = 30 * time.Second
	streamQuiet  = 45 * time.Second
	streamFirst  = time.Second
	streamMax    = time.Minute
	streamGood   = 5 * time.Second
	maxReply     = 16 << 20
	maxEventLine = 64 << 10

	errorBody     = 64 << 10
	mostRedirects = 10
)

var (
	errNoServer  = errors.New("the team server does not answer")
	errOldClient = &boardwire.Error{Code: boardwire.CodeTooOldClient, Message: "Update Clubmate: the team server needs a newer version."}
	errOldServer = &boardwire.Error{Code: boardwire.CodeTooOldServer, Message: "The team server needs an update. Ask whoever runs it."}
	errWrongBlob = errors.New("the team server gave another file than asked")
)

type boardClient struct {
	server string
	token  string
	http   *http.Client
	quiet  time.Duration
	first  time.Duration
	greet  atomic.Bool
}

func newBoardClient(server string, token []byte) (*boardClient, error) {
	server, err := boardwire.ServerURL(server)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: callTimeout}
	return &boardClient{
		server: server,
		token:  string(token),
		quiet:  streamQuiet,
		first:  streamFirst,
		http: &http.Client{
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment, DialContext: dialer.DialContext, TLSHandshakeTimeout: callTimeout,
				ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
					return errors.New("the team server sends to another address")
				}
				if len(via) >= mostRedirects {
					return errors.New("the team server redirects too many times")
				}
				return nil
			},
		},
	}, nil
}

func (c *boardClient) close() {
	c.http.CloseIdleConnections()
}

func (c *boardClient) hello(ctx context.Context) error {
	if c.greet.Load() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodGet, boardwire.PathHello, nil)
	if err != nil {
		return err
	}
	var hi boardwire.Hello
	if err := c.do(req, &hi); err != nil {
		return err
	}
	switch {
	case hi.Min > boardwire.Protocol:
		return errOldClient
	case hi.Protocol < boardwire.MinProtocol:
		return errOldServer
	}
	c.greet.Store(true)
	return nil
}

func (c *boardClient) join(ctx context.Context, args boardwire.JoinArgs) (boardwire.JoinReply, error) {
	var out boardwire.JoinReply
	if err := c.hello(ctx); err != nil {
		return out, err
	}
	return out, c.post(ctx, boardwire.PathJoin, args, &out, callTimeout)
}

func (c *boardClient) call(ctx context.Context, method, board string, in, out any) error {
	if err := c.hello(ctx); err != nil {
		return err
	}
	args, err := json.Marshal(in)
	if err != nil {
		return err
	}
	limit := callTimeout
	if method == boardwire.MethodPublish || method == boardwire.MethodChanges {
		limit = largeTimeout
	}
	return c.post(ctx, boardwire.PathRPC, boardwire.Call{Method: method, Board: board, Args: args}, out, limit)
}

func (c *boardClient) post(ctx context.Context, path string, in, out any, limit time.Duration) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := c.request(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	var reply boardwire.Reply
	if err := c.do(req, &reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return reply.Error
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Result, out)
}

func (c *boardClient) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.server+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(boardwire.ProtocolHeader, strconv.Itoa(boardwire.Protocol))
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

func (c *boardClient) do(req *http.Request, out any) error {
	res, err := c.send(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
	if err != nil {
		return c.lost(err)
	}
	if len(raw) > maxReply {
		return errors.New("the answer of the team server is too large")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("the answer of the team server is not readable")
	}
	return nil
}

func (c *boardClient) send(req *http.Request) (*http.Response, error) {
	res, err := c.http.Do(req)
	if err != nil {
		return nil, c.lost(err)
	}
	if res.StatusCode < http.StatusBadRequest {
		return res, nil
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, errorBody))
	var reply boardwire.Reply
	if json.Unmarshal(raw, &reply) == nil && reply.Error != nil && reply.Error.Code != "" {
		return nil, reply.Error
	}
	return nil, c.lost(fmt.Errorf("status %d", res.StatusCode))
}

func (c *boardClient) lost(err error) error {
	c.greet.Store(false)
	if u, ok := errors.AsType[*url.Error](err); ok {
		err = u.Err
	}
	return fmt.Errorf("%w: %w", errNoServer, err)
}

func (c *boardClient) putBlob(ctx context.Context, board, sum string, raw []byte) error {
	ctx, cancel := context.WithTimeout(ctx, largeTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodPut, boardwire.PathBlobs+board+"/"+sum, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := c.send(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, errorBody))
	return res.Body.Close()
}

func (c *boardClient) getBlob(ctx context.Context, board, sum, into string) error {
	ctx, cancel := context.WithTimeout(ctx, largeTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodGet, boardwire.PathBlobs+board+"/"+sum, nil)
	if err != nil {
		return err
	}
	res, err := c.send(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := os.MkdirAll(filepath.Dir(into), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(into), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(res.Body, boardwire.MaxBlob+1))
	if closed := tmp.Close(); err == nil {
		err = closed
	}
	switch {
	case err != nil:
		return c.lost(err)
	case n > boardwire.MaxBlob || hex.EncodeToString(hash.Sum(nil)) != sum:
		return errWrongBlob
	}
	return os.Rename(tmp.Name(), into)
}

func (c *boardClient) follow(ctx context.Context, joined, lost func(), changed func(boardwire.Event)) {
	wait := c.first
	for {
		start, on := time.Now(), false
		_ = c.stream(ctx, func() { on = true; joined() }, changed)
		if ctx.Err() != nil {
			return
		}
		if on {
			lost()
		}
		if time.Since(start) > streamGood {
			wait = c.first
		}
		if !pluginsdk.Sleep(ctx, wait/2+rand.N(wait/2+1)) {
			return
		}
		wait = min(wait*2, streamMax)
	}
}

func (c *boardClient) stream(ctx context.Context, joined func(), changed func(boardwire.Event)) error {
	if err := c.hello(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(c.quiet, cancel)
	defer quiet.Stop()
	req, err := c.request(ctx, http.MethodGet, boardwire.PathEvents, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := c.send(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	joined()
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, maxEventLine)
	for lines.Scan() {
		quiet.Reset(c.quiet)
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		var ev boardwire.Event
		if json.Unmarshal([]byte(data), &ev) == nil && ev.Board != "" {
			changed(ev)
		}
	}
	return c.lost(lines.Err())
}
