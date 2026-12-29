package rpc

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
)

// Attached to the stdio connection, never taken from the request.
type instanceKey struct{}
type RemoteInstance interface{ Current() bool }

func WithRemoteInstance(ctx context.Context, instance RemoteInstance) context.Context {
	return context.WithValue(ctx, instanceKey{}, instance)
}

func remoteInstance(ctx context.Context) RemoteInstance {
	i, _ := ctx.Value(instanceKey{}).(RemoteInstance)
	return i
}

// Lock order: remote, clientsMu, line.mu. Never wait for a reply under these locks.
type remoteAccess struct {
	sync.Mutex
	pipe   *remotePipe
	ready  contract.AdmissionResult
	grants grants
}

type remotePipe struct {
	conn    *jsonrpc2.Conn
	process RemoteInstance
	pid     int
	ctx     context.Context
}

func connected(conn *jsonrpc2.Conn) bool {
	select {
	case <-conn.DisconnectNotify():
		return false
	default:
		return true
	}
}

func (p *remotePipe) live() bool {
	return p != nil && p.ctx.Err() == nil && p.process.Current() && connected(p.conn)
}

func (s *Server) attachRemote(ctx context.Context, conn *jsonrpc2.Conn, caller Caller) {
	instance := remoteInstance(ctx)
	if caller.PluginID != viewerPlugin || instance == nil || caller.PID <= 0 || !instance.Current() {
		return
	}
	p := &remotePipe{conn, instance, caller.PID, ctx}
	s.remote.Lock()
	defer s.remote.Unlock()
	if !p.live() {
		return
	}
	s.disableRemote()
	s.remote.pipe = p
	go func() {
		select {
		case <-ctx.Done():
		case <-conn.DisconnectNotify():
		}
		s.StopRemote(conn)
	}()
}

// StopRemote is also called synchronously before supervisor shutdown completes.
// A delayed disconnect of the previous process cannot disable its successor.
func (s *Server) StopRemote(conn *jsonrpc2.Conn) {
	s.remote.Lock()
	defer s.remote.Unlock()
	if p := s.remote.pipe; p != nil && p.conn == conn {
		s.disableRemote()
		s.remote.pipe = nil
	}
}

func (s *Server) disableRemote() {
	if s.remote.pipe == nil {
		return
	}
	s.stopLines(nil)
	s.remote.ready = contract.AdmissionResult{}
	_, _ = s.computer.Admit(contract.AdmissionParams{Action: contract.AdmissionDisable})
}

// A retry of a committed revoke must not disconnect a replacement with the same id.
func (s *Server) stopLines(change *contract.AdmissionParams) {
	s.closeLines(change == nil, func(g grant) bool {
		return change == nil || g.Device == change.Device.Device && *g.Admission == *change.Expected
	})
}

// stopPerson closes the lines and drops the tickets of a person whose access changed. Their devices sign in again and get what
// they may see now; a frame or an answer that still waits on an old line is not sent. Called with the lock of remote held, after
// the commit, so a new line starts with the new rights.
func (s *Server) stopPerson(person string) {
	s.closeLines(false, func(g grant) bool { return g.Person == person })
}

// closeLines closes the lines of these grants, and with plugins also the lines of the plugin itself.
func (s *Server) closeLines(plugins bool, matches func(grant) bool) {
	maps.DeleteFunc(s.remote.grants.open, func(_ string, g grant) bool { return matches(g) })
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for conn, c := range s.clients {
		l := c.line
		l.mu.Lock()
		stop := l.ticket != nil && matches(*l.ticket) || plugins && l.by.Kind == contract.KindPlugin && l.pid == s.remote.pipe.pid
		if stop {
			l.signed = false
			l.cancel()
		}
		l.mu.Unlock()
		if stop {
			delete(s.clients, conn)
			// Skip the normal drain. Queued frames belong to the revoked binding.
			if l.queue != nil {
				_ = l.queue.Conn.Close()
			} else {
				go conn.Close()
			}
		}
	}
}

func (s *Server) onlyRemote(ctx context.Context, does string, ready bool) error {
	p := s.remote.pipe
	if !p.live() || p.conn != connFrom(ctx) || CallerFrom(ctx) != (Caller{PluginID: viewerPlugin, PID: p.pid}) || ready && s.remote.ready.State != contract.AdmissionReady {
		return fmt.Errorf("%w: only the plugin %s %s", ErrDenied, viewerPlugin, does)
	}
	return nil
}

// The private verify response also restores remote's routing index.
type admissionReply struct {
	contract.AdmissionResult
	Devices []contract.DeviceBinding `json:"devices,omitempty"`
}

func (s *Server) admission(ctx context.Context, p contract.AdmissionParams) (admissionReply, error) {
	s.remote.Lock()
	defer s.remote.Unlock()
	if err := s.onlyRemote(ctx, "verifies the computer", false); err != nil {
		return admissionReply{}, err
	}
	if p.Action != contract.AdmissionBegin && p.Action != contract.AdmissionDisable && (p.Check == "" || p.Check != s.remote.ready.Check) {
		return admissionReply{}, ErrDenied
	}
	change := s.remote.ready.State == contract.AdmissionReady && p.ChangesDevice()
	if !change {
		s.remote.ready = contract.AdmissionResult{}
		s.stopLines(nil)
	}
	result, err := s.computer.AdmitContext(ctx, p)
	if err != nil || !s.remote.pipe.live() {
		if !change || !s.remote.pipe.live() {
			s.disableRemote()
		}
		if err == nil {
			err = ErrDenied
		}
		return admissionReply{}, err
	}
	out := admissionReply{AdmissionResult: result}
	if change {
		if p.Action != contract.AdmissionBind {
			s.stopLines(&p)
		}
	} else {
		if result.State == contract.AdmissionReady {
			out.Devices, err = s.people.Index(ctx, result.Computer, result.Generation)
			if !s.remote.pipe.live() {
				err = ErrDenied
			}
			if err != nil {
				s.disableRemote()
				return admissionReply{}, err
			}
		}
		s.remote.ready = result
	}
	return out, nil
}

// A journal attempt can outlive its request and run with WithoutCancel.
func (s *Server) checkLine(ctx context.Context) error {
	s.remote.Lock()
	defer s.remote.Unlock()
	l := lineFrom(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.signed || l.ticket == nil || ctx.Err() != nil || !connected(connFrom(ctx)) || l.ticket.pipe != s.remote.pipe || !l.ticket.pipe.live() {
		return ErrDenied
	}
	return nil
}
