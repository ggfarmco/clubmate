package proc

import "time"

const maxAncestors = 64

// Ancestor is one step of the way from a process up to the first one.
type Ancestor struct {
	PID     int
	PPID    int
	UID     int
	Program string
	Start   time.Time
}

// Ancestry gives a process and its parents, nearest first. A parent that ended before it was read cuts the list.
func Ancestry(pid int) []Ancestor {
	var out []Ancestor
	for pid > 1 && len(out) < maxAncestors {
		a, err := Lookup(pid)
		if err != nil {
			break
		}
		out = append(out, a)
		pid = a.PPID
	}
	return out
}
