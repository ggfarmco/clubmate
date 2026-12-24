package bashcmd

import (
	"errors"
	"strings"
)

var (
	ErrOpenQuote = errors.New("a quote or a bracket is not closed")
	ErrCommands  = errors.New("more than one command")
	ErrRedirect  = errors.New("a redirect")
	ErrComment   = errors.New("a comment")
	ErrVariable  = errors.New("a variable")
	ErrPattern   = errors.New("a file pattern")
	ErrTooLong   = errors.New("too many characters")
)

func Words(line string) ([]string, error) {
	if len(line) > maxLen {
		return nil, ErrTooLong
	}
	p := &parser{src: line}
	p.commands(0, 0)
	switch {
	case p.bad || p.unread:
		return nil, ErrOpenQuote
	case p.shell != nil:
		return nil, p.shell
	case len(p.out) == 0:
		return nil, nil
	case len(p.out) > 1:
		return nil, ErrCommands
	}
	return p.out[0].Words, nil
}

func (p *parser) note(c *commandState, i int) {
	if p.shell != nil {
		return
	}
	switch ch := p.src[i]; {
	case strings.IndexByte(";&|()`\n", ch) >= 0, ch == '$' && strings.HasPrefix(p.src[i+1:], "("):
		p.shell = ErrCommands
	case ch == '<' || ch == '>':
		p.shell = ErrRedirect
	case ch == '#' && !c.inWord:
		p.shell = ErrComment
	case ch == '$' && i+1 < len(p.src) && variable(p.src[i+1]):
		p.shell = ErrVariable
	case ch == '*' || ch == '?':
		p.shell = ErrPattern
	}
}

func variable(next byte) bool {
	return next == '{' || next == '_' || next >= '0' && next <= '9' || next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z'
}
