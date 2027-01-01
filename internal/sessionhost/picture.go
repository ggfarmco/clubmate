package sessionhost

import "strings"

// picture keeps of a full-screen program's stored output only what draws: the output since it took the screen, without what
// acts a second time in the terminal (clipboard writes, notifications, the bell), what the terminal answers as if the user
// typed it, and the keyboard modes that the prelude has set.
func picture(p []byte) []byte {
	var out []byte
	first := true
	for i := 0; i < len(p); {
		switch p[i] {
		case 0x07:
			// The stored output can start inside a string; this bell then ends it.
			if first {
				out = out[:0]
			}
			i++
			continue
		case 0x05:
			i++
			continue
		case 0x1b:
		default:
			out = append(out, p[i])
			i++
			continue
		}
		if i+1 == len(p) {
			return out
		}
		switch kind := p[i+1]; kind {
		case '\\':
			if first {
				out = out[:0]
			}
			i += 2
		case ']', 'P', '_', '^', 'X':
			n := stringEnd(p[i+2:], kind == ']')
			if n < 0 {
				return out
			}
			i += 2 + n
		case 'Z':
			i += 2
		case '[':
			c, n, complete := readCSI(p[i:])
			if !complete {
				return out
			}
			switch {
			case c.entersAltScreen():
				out = out[:0]
			case c.draws():
				out = append(out, p[i:i+n]...)
			}
			i += n
		default:
			out = append(out, p[i])
			i++
		}
		first = false
	}
	return out
}

// stringEnd gives the length of a control string with its end, or -1 when it has none. Only an OSC can end with a bell.
func stringEnd(p []byte, bell bool) int {
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case 0x07:
			if bell {
				return i + 1
			}
		case 0x18, 0x1a:
			return i + 1
		case 0x1b:
			if i+1 == len(p) {
				return -1
			}
			if p[i+1] == '\\' {
				return i + 2
			}
			return i
		}
	}
	return -1
}

func (c csi) entersAltScreen() bool {
	return c.prefix == '?' && c.inter == "" && c.final == 'h' && c.names(altScreenModes...)
}

func (c csi) draws() bool {
	switch {
	case c.final == 0:
		return false
	case c.prefix == '?':
		// With resize reports on, the terminal types one at once.
		return c.inter == "" && (c.final == 'J' || c.final == 'K' || (c.final == 'h' || c.final == 'l') && !c.names(resizeEventMode))
	case c.prefix != 0:
		return false
	case c.inter == "":
		return strings.IndexByte("cintx", c.final) < 0
	case c.inter == "$":
		return c.final != 'p' && c.final != 'w'
	}
	return c.inter != "*"
}
