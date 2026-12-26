package agentpick

import (
	"encoding/json"

	"clubmate/pkg/sdui"
)

type SeenPick struct {
	Pick *Pick `json:"pick"`
}

func WithSeen(n sdui.Node, seen string) sdui.Node {
	children := make([]sdui.Node, len(n.Children))
	for i, c := range n.Children {
		children[i] = WithSeen(c, seen)
	}
	n.Children = children
	if n.Props["action"] != Action {
		return n
	}
	value, _ := json.Marshal(n.Props["value"])
	if pick, err := Picked(n.ID, value); err == nil {
		act := sdui.Event(Action)
		act.Value = map[string]any{"pick": pick, "seen": seen}
		n.On = map[string]sdui.Action{sdui.OnTap: act}
	}
	return n
}

func PickedSeen(value json.RawMessage) (Pick, error) {
	var got SeenPick
	if json.Unmarshal(value, &got) != nil || got.Pick == nil {
		return Pick{}, errNoPick
	}
	return *got.Pick, nil
}

func SeenFields(command string, args json.RawMessage) []any {
	return []any{command, FromArgs(args)}
}
