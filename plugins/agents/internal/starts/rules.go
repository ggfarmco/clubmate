package starts

import "clubmate/plugins/internal/agentsapi"

type Facts struct {
	Coming  bool
	Closed  bool
	Session bool
	Unsaved bool
}

func Answer(f Facts) string {
	switch {
	case f.Session && !f.Unsaved:
		return agentsapi.StartExists
	case f.Session, f.Coming:
		return agentsapi.StartPreparing
	case f.Closed:
		return agentsapi.StartClosed
	}
	return agentsapi.StartAbsent
}
