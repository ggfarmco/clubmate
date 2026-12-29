package rpc

import (
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

// Pretend makes the line of a paired device the line of another person, who has these grants.
// It saves a test the invitation and the Allow.
func (s *Server) Pretend(device, person string) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for _, c := range s.clients {
		c.line.mu.Lock()
		if c.line.by.Device == device {
			c.line.by.Person = person
		}
		c.line.mu.Unlock()
	}
}

func (s *Server) SetGrants(fn func(person string) []contract.Grant) { s.grants = fn }

func (s *Server) People() *people.People { return s.people }
