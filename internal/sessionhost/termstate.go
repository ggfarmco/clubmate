package sessionhost

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxAltCarry     = 32
	maxQueryBytes   = 512
	maxKittyStack   = 16
	resizeEventMode = 2048
)

var (
	altScreenReset = []byte("\x1b[?1049h\x1b[2J\x1b[H")
	cleanScreen    = []byte("\x1b[r\x1b[m\x1b[2J\x1b[H")
	altScreenModes = []int{47, 1047, 1049}
	replayedModes  = []int{1, 1000, 1002, 1003, 1004, 1005, 1006, 1015, 1016, 2004, 2027, 2031}
)

type termState struct {
	alt     bool
	modes   map[int]bool
	kitty   []int
	queries []byte
	carry   []byte
	report  bool
}

type csi struct {
	prefix byte
	params string
	inter  string
	final  byte
}

func (s *termState) feed(p []byte, detached bool) {
	data := p
	if len(s.carry) > 0 {
		data = append(s.carry, p...)
	}
	s.carry = nil
	for i := 0; i < len(data); {
		j := bytes.IndexByte(data[i:], 0x1b)
		if j < 0 {
			return
		}
		i += j
		n, complete := s.parse(data[i:], detached)
		if !complete {
			if len(data)-i <= maxAltCarry {
				s.carry = slices.Clone(data[i:])
			}
			return
		}
		i += n
	}
}

func (s *termState) prelude() []byte {
	out := slices.Clone(altScreenReset)
	for _, m := range replayedModes {
		if s.modes[m] {
			out = fmt.Appendf(out, "\x1b[?%dh", m)
		}
	}
	if k := s.kittyFlags(); k > 0 {
		out = fmt.Appendf(out, "\x1b[>%du", k)
	}
	return out
}

func (s *termState) takeQueries() []byte {
	q := s.queries
	s.queries = nil
	return q
}

func (s *termState) takeSizeReport() bool {
	r := s.report
	s.report = false
	return r
}

func (s *termState) resizeEvents() bool {
	return s.modes[resizeEventMode]
}

func (s *termState) parse(seq []byte, detached bool) (int, bool) {
	if len(seq) < 2 {
		return 0, false
	}
	if seq[1] == 'c' {
		*s = termState{}
		return 2, true
	}
	if seq[1] != '[' {
		return 1, true
	}
	c, n, complete := readCSI(seq)
	if !complete {
		return 0, false
	}
	if c.final == 0 {
		return n, true
	}
	if s.isQuery(c) {
		if detached && s.alt && len(s.queries)+n <= maxQueryBytes {
			s.queries = append(s.queries, seq[:n]...)
		}
	} else {
		s.apply(c)
	}
	return n, true
}

// readCSI reads the control sequence at the start of seq and its length. A sequence that breaks off has no final byte.
func readCSI(seq []byte) (c csi, n int, complete bool) {
	j := 2
	if j < len(seq) && strings.IndexByte("<=>?", seq[j]) >= 0 {
		c.prefix = seq[j]
		j++
	}
	start := j
	for j < len(seq) && (seq[j] == ';' || seq[j] == ':' || seq[j] >= '0' && seq[j] <= '9') {
		j++
	}
	c.params = string(seq[start:j])
	start = j
	for j < len(seq) && seq[j] >= 0x20 && seq[j] <= 0x2f {
		j++
	}
	c.inter = string(seq[start:j])
	if j == len(seq) {
		return csi{}, 0, false
	}
	if seq[j] < 0x40 || seq[j] > 0x7e {
		return csi{}, j, true
	}
	c.final = seq[j]
	return c, j + 1, true
}

// names tells whether the parameters hold one of the modes.
func (c csi) names(modes ...int) bool {
	for p := range strings.SplitSeq(c.params, ";") {
		if m, err := strconv.Atoi(p); err == nil && slices.Contains(modes, m) {
			return true
		}
	}
	return false
}

func (s *termState) isQuery(c csi) bool {
	switch {
	case c.prefix == '?' && c.inter == "$" && c.final == 'p':
		return true
	case c.prefix == '?' && c.params == "" && c.inter == "" && c.final == 'u':
		return true
	default:
		return c.prefix == 0 && c.inter == "" && c.final == 'c' && (c.params == "" || c.params == "0")
	}
}

func (s *termState) apply(c csi) {
	if c.inter != "" {
		return
	}
	switch {
	case c.prefix == '?' && (c.final == 'h' || c.final == 'l'):
		s.setModes(c.params, c.final == 'h')
	case c.prefix == '>' && c.final == 'u':
		s.kitty = append(s.kitty, param(c.params, 0, 0))
		if len(s.kitty) > maxKittyStack {
			s.kitty = s.kitty[1:]
		}
	case c.prefix == '<' && c.final == 'u':
		s.kitty = s.kitty[:max(0, len(s.kitty)-param(c.params, 0, 1))]
	case c.prefix == '=' && c.final == 'u':
		s.setKitty(param(c.params, 0, 0), param(c.params, 1, 1))
	}
}

func (s *termState) setModes(params string, on bool) {
	for p := range strings.SplitSeq(params, ";") {
		m, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		switch {
		case slices.Contains(altScreenModes, m):
			s.alt = on
			if !on {
				s.queries = nil
			}
		case m == resizeEventMode:
			s.report = s.report || on && !s.modes[m]
			s.setMode(m, on)
		case slices.Contains(replayedModes, m):
			s.setMode(m, on)
		}
	}
}

func (s *termState) setMode(m int, on bool) {
	if s.modes == nil {
		s.modes = map[int]bool{}
	}
	s.modes[m] = on
}

func (s *termState) setKitty(flags, mode int) {
	if len(s.kitty) == 0 {
		s.kitty = []int{0}
	}
	top := &s.kitty[len(s.kitty)-1]
	switch mode {
	case 1:
		*top = flags
	case 2:
		*top |= flags
	case 3:
		*top &^= flags
	}
}

func (s *termState) kittyFlags() int {
	if len(s.kitty) == 0 {
		return 0
	}
	return s.kitty[len(s.kitty)-1]
}

func param(params string, i, def int) int {
	for n, p := range strings.Split(params, ";") {
		if n != i {
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil || v == 0 && def != 0 {
			return def
		}
		return v
	}
	return def
}
