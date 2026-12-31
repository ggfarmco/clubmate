package fswatch

type pending struct {
	keep         func(string) bool
	overflowOver int
	seen         map[string]struct{}
	paths        []string
	overflow     bool
}

func newPending(keep func(string) bool, overflowOver int) *pending {
	return &pending{keep: keep, overflowOver: overflowOver, seen: map[string]struct{}{}}
}

func (p *pending) empty() bool {
	return !p.overflow && len(p.paths) == 0
}

func (p *pending) record(path string) {
	if p.overflow {
		return
	}
	if _, ok := p.seen[path]; ok || !p.keep(path) {
		return
	}
	p.seen[path] = struct{}{}
	p.paths = append(p.paths, path)
	if len(p.paths) > p.overflowOver {
		p.setOverflow()
	}
}

func (p *pending) setOverflow() {
	p.overflow = true
	p.paths = nil
	p.seen = nil
}

func (p *pending) emit(fn func(paths []string, overflow bool)) {
	if p.overflow {
		fn(nil, true)
	} else if len(p.paths) > 0 {
		fn(p.paths, false)
	}
	*p = *newPending(p.keep, p.overflowOver)
}
