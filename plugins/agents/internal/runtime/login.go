package runtime

import (
	"context"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
)

type LoginWatch struct {
	sessions sessions
	limits   []string
	now      func() time.Time
	wake     chan struct{}

	mu    sync.Mutex
	cli   CLI
	reset bool
	sched schedule
}

func NewLoginWatch(s sessions, limits []string) *LoginWatch {
	return &LoginWatch{sessions: s, limits: limits, now: time.Now, wake: make(chan struct{}, 1)}
}

func (w *LoginWatch) Run(quit <-chan struct{}, every time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-quit
		cancel()
	}()
	go pluginsdk.Every(ctx, every, w.poke)
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
			w.pass(ctx)
		}
	}
}

func (w *LoginWatch) Use(cli CLI) {
	w.mu.Lock()
	w.cli = cli
	w.mu.Unlock()
	w.poke()
}

func (w *LoginWatch) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reset = true
}

func (w *LoginWatch) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *LoginWatch) pass(ctx context.Context) {
	cli, sched := w.begin()
	if len(cli.Argv) == 0 || !w.sessions.SignInWaits() {
		return
	}
	login := cli.Status(ctx)
	switch {
	case !login.Known:
		return
	case !login.In:
		w.keep(schedule{})
		return
	case !sched.due(login.Key, w.now()):
		return
	}
	proved := cli.Ping(ctx, w.limits)
	w.keep(sched.after(login.Key, proved, w.now()))
	if proved {
		w.sessions.LoginWorks()
	}
}

func (w *LoginWatch) begin() (CLI, schedule) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reset {
		w.reset, w.sched = false, schedule{}
	}
	return w.cli, w.sched
}

func (w *LoginWatch) keep(s schedule) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sched = s
}
