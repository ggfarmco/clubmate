package masking

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	Grace     = 3 * time.Second
	fetchWait = 25 * time.Second
	retry     = 30 * time.Second
)

type Host interface {
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
}

type Book struct {
	mu     sync.Mutex
	values map[string]secretmask.Value
	set    atomic.Pointer[secretmask.Masker]
	grace  context.Context
	settle context.CancelFunc
	again  *time.Timer
}

func (b *Book) Open() {
	b.grace, b.settle = context.WithCancel(pluginsdk.Own("read the values to mask"))
}

func (b *Book) Wait() {
	if b != nil && b.grace != nil {
		<-b.grace.Done()
	}
}

func (b *Book) Settle() { b.settle() }

func (b *Book) Refresh(host Host, report func(what string, err error)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.again != nil {
		b.again.Stop()
	}
	ctx, cancel := context.WithTimeout(pluginsdk.Own("read the values to mask"), fetchWait)
	defer cancel()
	again := func() { b.Refresh(host, report) }
	var reply secretsapi.MaskValues
	if err := host.RunCommand(ctx, cmdid.SecretsMaskValues, "", struct{}{}, &reply); err != nil {
		if secretsapi.Missing(err) {
			b.settle()
		}
		if !pluginsdk.Down(err) {
			report("read the values to mask", err)
			b.again = time.AfterFunc(retry, again)
		}
		return
	}
	b.keepLocked(reply)
	if reply.Partly {
		b.again = time.AfterFunc(retry, again)
		return
	}
	b.settle()
}

func (b *Book) Keep(reply secretsapi.MaskValues) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.keepLocked(reply)
}

func (b *Book) keepLocked(reply secretsapi.MaskValues) {
	next := map[string]secretmask.Value{}
	if reply.Partly {
		next = b.values
	}
	if next == nil {
		next = map[string]secretmask.Value{}
	}
	for _, v := range reply.Values {
		next[v.Name] = v
	}
	b.values = next
	list := make([]secretmask.Value, 0, len(next))
	for _, v := range next {
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b secretmask.Value) int { return cmp.Compare(a.Name, b.Name) })
	b.set.Store(secretmask.New(list))
}

func (b *Book) Masker() *secretmask.Masker {
	if b == nil {
		return nil
	}
	m := b.set.Load()
	if m == nil || m.Empty() {
		return nil
	}
	return m
}

func (b *Book) Text(s string) (string, []string) {
	m := b.Masker()
	if m == nil {
		return s, nil
	}
	return m.Mask(s)
}
