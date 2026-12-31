package sdui

import (
	"maps"
	"time"
)

// Returned is a text or a pick that goes back to the person. The server keeps it until a client sends OnTook with its id.
// Device names the device that asked for it; with none, the first client that shows the node takes it.
// A client puts Text under what is in the field already; Value never replaces a newer pick. No Field is the node itself.
type Returned struct {
	ID     string    `json:"id"`
	Device string    `json:"device,omitempty"`
	Text   string    `json:"text,omitempty"`
	Field  string    `json:"field,omitempty"`
	Value  any       `json:"value,omitempty"`
	At     time.Time `json:"at"`
}

// GiveBack puts returned items on a composer or a form. The plugin handles the event OnTook, whose value is {id}, and forgets the item.
func GiveBack(n Node, items []Returned) Node {
	if len(items) == 0 {
		return n
	}
	n = withProp(n, "returned", items)
	n.On = maps.Clone(n.On)
	if n.On == nil {
		n.On = map[string]Action{}
	}
	n.On[OnTook] = Event(OnTook)
	return n
}
