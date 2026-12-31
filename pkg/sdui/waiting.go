package sdui

import "errors"

// WaitingRow is one message that waits above the composer.
type WaitingRow struct {
	From   string // the session that wrote it
	By     string // who wrote it when it is no session and no person
	Text   string
	Start  string // how the text begins, on one line
	More   bool   // Start does not hold the whole text
	Voice  bool
	Count  string // what is attached
	Timing string // when it goes
	Reason string // why it did not go
	Note   string // what its buttons do
}

// Waiting shows each message on one line; a press opens its text in place. older is for a client that does not know the node.
func Waiting(id string, rows []Node, older Node) Node {
	return Node{Type: "waiting", ID: id, Children: rows, Fallback: &older}
}

func WaitingLine(id string, row WaitingRow, buttons ...Node) Node {
	props := map[string]any{}
	for key, value := range map[string]string{
		"from": row.From, "by": row.By, "text": row.Text, "start": row.Start, "count": row.Count,
		"timing": row.Timing, "reason": row.Reason, "note": row.Note,
	} {
		withOptional(props, key, value)
	}
	if row.More {
		props["more"] = true
	}
	if row.Voice {
		props["voice"] = true
	}
	return Node{Type: "waitingRow", ID: id, Props: props, Children: buttons}
}

func waitingRowCheck(_ *validator, n Node) error {
	if n.ID == "" {
		return errors.New("needs an id: a client keeps by it which row is open")
	}
	return nil
}
