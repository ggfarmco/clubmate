package fifoenv

import (
	"errors"
	"slices"
)

const maxDepth = 256

var errLookup = errors.New("the processes that read the file were not found out")

func describe(pid int) (proc, error) {
	p := proc{pid: pid}
	for at := pid; at > 1; {
		parent, name, err := parentOf(at)
		if err != nil || len(p.parents) == maxDepth || slices.Contains(p.parents, parent) {
			return p, errLookup
		}
		if at == pid {
			p.name = name
		}
		p.parents = append(p.parents, parent)
		at = parent
	}
	return p, nil
}
