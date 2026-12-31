package runtime

import (
	"context"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/coalesce"
)

type LoginWatch struct {
	sessions sessions
	limits   []string
	now      func() time.Time
	runs     coalesce.Keyed
	ctx      context.Context
	stop     context.CancelFunc

	mu    sync.Mutex
	cli   CLI
	reset bool
	sched schedule
}

func NewLoginWatch(s sessions, limits []string) *LoginWatch {
	ctx, stop := context.WithCancel(pluginsdk.Own("watch the sign-in"))
	return &LoginWatch{sessions: s, limits: limits, now: time.Now, ctx: ctx, stop: stop}
}

func (w *LoginWatch) Run(quit <-chan struct{}, every time.Duration) {
	go pluginsdk.Every(w.ctx, every, func() { w.Check() })
	<-quit
	w.stop()
}

func (w *LoginWatch) Check() <-chan struct{} {
	return w.runs.Go("", func() { w.pass(w.ctx) })
}

func (w *LoginWatch) Use(cli CLI) {
	w.mu.Lock()
	w.cli = cli
	w.mu.Unlock()
	w.Check()
}

func (w *LoginWatch) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reset = true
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
