package testutil

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

type windowSide struct {
	Tree  json.RawMessage     `json:"tree"`
	State json.RawMessage     `json:"state"`
	Meta  json.RawMessage     `json:"meta"`
	Start bool                `json:"start"`
	End   bool                `json:"end"`
	Fetch map[string][]string `json:"fetch"`
}

func TestWindowVectors(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/sdui/testdata/frames/lists.json")
	require.NoError(t, err)
	var vectors []struct {
		Name       string
		Base, Next windowSide
		Ops        []sdui.Op
	}
	require.NoError(t, json.Unmarshal(raw, &vectors))
	require.NotEmpty(t, vectors)
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			base, err := json.Marshal(v.Base)
			require.NoError(t, err)
			w, err := NewScreenWindow(base, nil)
			require.NoError(t, err)
			w.nodes["chat"].start, w.nodes["chat"].end = v.Base.Start, v.Base.End
			require.NoError(t, w.Apply(v.Ops, nil))
			chat := w.nodes["chat"]
			require.JSONEq(t, string(v.Next.Tree), string(w.Tree()))
			require.Equal(t, []bool{v.Next.Start, v.Next.End}, []bool{chat.start, chat.end})
			require.ElementsMatch(t, v.Next.Fetch["chat"], w.Fetch["chat"])
			require.JSONEq(t, string(v.Next.State), string(w.State))
			require.JSONEq(t, string(v.Next.Meta), string(w.Meta))
		})
	}
}
