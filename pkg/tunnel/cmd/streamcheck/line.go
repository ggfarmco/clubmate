package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"clubmate/pkg/tunnel"
)

const (
	callWait  = 15 * time.Second
	ssePrefix = "data: "
)

type options struct {
	mac     string
	relay   string
	ticket  string
	device  string
	token   string
	hostKey []byte
	signer  ed25519.PrivateKey
}

type line struct {
	ch    *tunnel.Channel
	send  func(body []byte) error
	recv  func() ([]byte, error)
	close func()
}

func askHostKey(ctx context.Context, o options) ([]byte, error) {
	nonce := make([]byte, tunnel.KeyNonceSize)
	_, _ = rand.Read(nonce)
	q := url.Values{"device": {o.device}, "nonce": {base64.RawURLEncoding.EncodeToString(nonce)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.mac+tunnel.HostKeyPath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, refused(res)
	}
	var got tunnel.HostKey
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, err
	}
	token := sha256.Sum256([]byte(o.token))
	if !hmac.Equal(got.Proof, tunnel.HostKeyProof(token[:], nonce, got.Key)) {
		return nil, errors.New("the key of the computer is not proved")
	}
	return got.Key, nil
}

func openLine(ctx context.Context, o options) (*line, error) {
	if o.relay != "" {
		return overRelay(ctx, o)
	}
	return overSocket(ctx, o)
}

func opening(ch *tunnel.Channel, o options) ([]byte, uint32, error) {
	body, err := json.Marshal(tunnel.StreamOpen{Key: o.signer.Public().(ed25519.PublicKey), Sign: ch.Sign(o.signer, o.device)})
	if err != nil {
		return nil, 0, err
	}
	head := tunnel.RequestHead{Method: http.MethodGet, Path: tunnel.StreamPath, Header: map[string]string{"Authorization": "Bearer " + o.token}}
	return sealRequest(ch, head, body)
}

func sealRequest(ch *tunnel.Channel, head tunnel.RequestHead, body []byte) ([]byte, uint32, error) {
	plain, flags, err := tunnel.PackRequest(head, body, ch.Dict)
	if err != nil {
		return nil, 0, err
	}
	return ch.SealRequest(flags, plain)
}

func openReply(ch *tunnel.Channel, m tunnel.Message, re uint32) (tunnel.ReplyHead, []byte, error) {
	var head tunnel.ReplyHead
	if err := m.Answers(re, 0); err != nil {
		return head, nil, err
	}
	raw, body, err := tunnel.Unpack(m, ch.Dict, tunnel.MaxUp)
	if err != nil {
		return head, nil, err
	}
	return head, body, json.Unmarshal(raw, &head)
}

func overSocket(ctx context.Context, o options) (*line, error) {
	conn, _, err := websocket.Dial(ctx, o.mac+tunnel.StreamPath, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(tunnel.MaxFrame)
	l, err := socketLine(ctx, conn, o)
	if err != nil {
		conn.CloseNow()
	}
	return l, err
}

func socketLine(ctx context.Context, conn *websocket.Conn, o options) (*line, error) {
	hs, msg1, err := tunnel.Initiate(o.hostKey, nil, []int{tunnel.DictV1}, "")
	if err != nil {
		return nil, err
	}
	if err := conn.Write(ctx, websocket.MessageBinary, msg1); err != nil {
		return nil, err
	}
	_, msg2, err := conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	ch, err := hs.Finish(tunnel.SocketChannel(msg1), msg2)
	if err != nil {
		return nil, err
	}
	ch.Strict()
	first, re, err := opening(ch, o)
	if err != nil {
		return nil, err
	}
	if err := conn.Write(ctx, websocket.MessageBinary, first); err != nil {
		return nil, err
	}
	next := func() (tunnel.Message, error) {
		_, frame, err := conn.Read(ctx)
		if err != nil {
			return tunnel.Message{}, err
		}
		return ch.ReadMessage(bytes.NewReader(frame))
	}
	if _, err := accepted(ch, next, re); err != nil {
		return nil, err
	}
	var up uint32
	send := func(body []byte) error {
		up++
		frame, err := ch.SealChunk(tunnel.TypeChunk, re, up, body)
		if err != nil {
			return err
		}
		return conn.Write(ctx, websocket.MessageBinary, frame)
	}
	return &line{ch: ch, send: send, recv: chunks(ch, next, re), close: func() { conn.CloseNow() }}, nil
}

func accepted(ch *tunnel.Channel, next func() (tunnel.Message, error), re uint32) (string, error) {
	m, err := next()
	if err != nil {
		return "", err
	}
	head, body, err := openReply(ch, m, re)
	if err != nil {
		return "", err
	}
	if head.Status != http.StatusOK {
		return "", fmt.Errorf("refused: %d %s", head.Status, strings.TrimSpace(string(body)))
	}
	return head.Header[tunnel.HeaderLine], nil
}

func chunks(ch *tunnel.Channel, next func() (tunnel.Message, error), re uint32) func() ([]byte, error) {
	var seq uint32
	return func() ([]byte, error) {
		m, err := next()
		if err != nil {
			return nil, err
		}
		seq++
		body, err := ch.OpenChunk(m, re, seq, tunnel.MaxUp)
		if err == nil && m.Type == tunnel.TypeEnd {
			err = io.EOF
		}
		return body, err
	}
}

func overRelay(ctx context.Context, o options) (*line, error) {
	hash := sha256.Sum256([]byte(o.ticket))
	hs, msg1, err := tunnel.Initiate(o.hostKey, nil, []int{tunnel.DictV1}, hex.EncodeToString(hash[:]))
	if err != nil {
		return nil, err
	}
	res, err := o.post(ctx, "open", "", msg1)
	if err != nil {
		return nil, err
	}
	msg2, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		return nil, err
	}
	ch, err := hs.Finish(res.Header.Get(headerChannel), msg2)
	if err != nil {
		return nil, err
	}
	first, re, err := opening(ch, o)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	res, err = o.post(ctx, "stream", ch.ID, first)
	if err != nil {
		cancel()
		return nil, err
	}
	next := events(ch, res.Body)
	id, err := accepted(ch, next, re)
	if err != nil {
		cancel()
		return nil, err
	}
	var up uint64
	send := func(body []byte) error {
		up++
		return o.up(ctx, ch, id, up, body)
	}
	return &line{ch: ch, send: send, recv: chunks(ch, next, re), close: cancel}, nil
}

func (o options) up(ctx context.Context, ch *tunnel.Channel, id string, seq uint64, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	head := tunnel.RequestHead{Method: http.MethodPost, Path: tunnel.StreamUpPath, Header: map[string]string{tunnel.HeaderLine: id, tunnel.HeaderSeq: strconv.FormatUint(seq, 10)}}
	sealed, re, err := sealRequest(ch, head, body)
	if err != nil {
		return err
	}
	res, err := o.post(ctx, "call", ch.ID, sealed)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	m, err := ch.ReadMessage(res.Body)
	if err != nil {
		return err
	}
	got, why, err := openReply(ch, m, re)
	if err == nil && got.Status != http.StatusNoContent {
		err = fmt.Errorf("up refused: %d %s", got.Status, strings.TrimSpace(string(why)))
	}
	return err
}

func (o options) post(ctx context.Context, what, channel string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.relay+"/v1/d/"+what, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerTicket, o.ticket)
	if channel != "" {
		req.Header.Set(headerChannel, channel)
	}
	res, err := http.DefaultClient.Do(req)
	if err == nil && res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		return nil, refused(res)
	}
	return res, err
}

func events(ch *tunnel.Channel, body io.Reader) func() (tunnel.Message, error) {
	in := bufio.NewReader(body)
	batch := &bytes.Reader{}
	return func() (tunnel.Message, error) {
		for {
			if batch.Len() > 0 {
				return ch.ReadMessage(batch)
			}
			row, err := in.ReadString('\n')
			if err != nil {
				return tunnel.Message{}, err
			}
			if !strings.HasPrefix(row, ssePrefix) {
				continue
			}
			frame, err := parseSSE(row)
			if err != nil {
				return tunnel.Message{}, err
			}
			batch.Reset(frame)
		}
	}
}

func parseSSE(row string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimPrefix(strings.TrimRight(row, "\r\n"), ssePrefix))
}

func refused(res *http.Response) error {
	why, _ := io.ReadAll(io.LimitReader(res.Body, 1<<10))
	return fmt.Errorf("%s: %d %s", res.Request.URL.Path, res.StatusCode, strings.TrimSpace(string(why)))
}
