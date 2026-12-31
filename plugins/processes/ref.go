package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	paramPID   = "pid"
	paramStart = "start"
)

var errNoRef = errors.New("invalid_params: name the process by its pid and its start time")

type procRef struct {
	pid   int
	start int64
}

func refAt(pid int, start time.Time) procRef {
	return procRef{pid: pid, start: start.UnixMicro()}
}

func refOf(n pluginsdk.ProcessNode) procRef {
	return refAt(n.Process.PID, n.Process.StartTime)
}

func parseRef(pid, start string) (procRef, error) {
	p, pidErr := strconv.Atoi(pid)
	s, startErr := strconv.ParseInt(start, 10, 64)
	if err := errors.Join(pidErr, startErr); err != nil || p <= 0 {
		return procRef{}, fmt.Errorf("%w: %q, %q", errNoRef, pid, start)
	}
	return procRef{pid: p, start: s}, nil
}

func refOfParams(p sdui.Params) (procRef, error) {
	return parseRef(p[paramPID], p[paramStart])
}

func refOfRow(id string) (procRef, error) {
	pid, start, _ := strings.Cut(id, "-")
	return parseRef(pid, start)
}

func (r procRef) row() string {
	return strconv.Itoa(r.pid) + "-" + strconv.FormatInt(r.start, 10)
}

func (r procRef) params() sdui.Params {
	return sdui.Params{paramPID: strconv.Itoa(r.pid), paramStart: strconv.FormatInt(r.start, 10)}
}

func (r procRef) in(nodes []pluginsdk.ProcessNode) (pluginsdk.ProcessNode, bool) {
	i := slices.IndexFunc(nodes, func(n pluginsdk.ProcessNode) bool { return refOf(n) == r })
	if i < 0 {
		return pluginsdk.ProcessNode{}, false
	}
	return nodes[i], true
}

func (r procRef) lives() bool {
	start, err := proc.StartTime(r.pid)
	return err == nil && refAt(r.pid, start) == r
}
