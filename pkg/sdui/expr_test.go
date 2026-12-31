package sdui_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

type exprVector struct {
	Name   string          `json:"name"`
	Src    *string         `json:"src"`
	AST    json.RawMessage `json:"ast"`
	State  map[string]any  `json:"state"`
	Env    sdui.Env        `json:"env"`
	Fields map[string]any  `json:"fields"`
	Item   map[string]any  `json:"item"`
	Now    string          `json:"now"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Pos int `json:"pos"`
	} `json:"error"`
}

func (v exprVector) scope(t *testing.T) sdui.Scope {
	s := sdui.Scope{State: v.State, Env: v.Env, Item: v.Item}
	if v.Fields != nil {
		s.Field = func(id string) any { return v.Fields[id] }
	}
	if v.Now != "" {
		now, err := time.Parse(time.RFC3339, v.Now)
		require.NoError(t, err)
		s.Now = now
	}
	return s
}

func TestExprVectors(t *testing.T) {
	files, err := filepath.Glob("testdata/expr/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		var vectors []exprVector
		require.NoError(t, json.Unmarshal(raw, &vectors))
		for _, v := range vectors {
			t.Run(filepath.Base(file)+"/"+v.Name, func(t *testing.T) {
				if v.Error != nil {
					_, err := sdui.ParseExpr(*v.Src)
					var exprErr *sdui.ExprError
					require.ErrorAs(t, err, &exprErr)
					assert.Equal(t, v.Error.Pos, exprErr.Pos, exprErr.Msg)
					return
				}
				if v.Src != nil {
					parsed, err := sdui.ParseExpr(*v.Src)
					require.NoError(t, err)
					assert.Equal(t, string(compact(t, v.AST)), string(parsed.AST()))
				}
				decoded, err := sdui.DecodeExpr(v.AST)
				require.NoError(t, err)
				assert.Equal(t, string(compact(t, v.AST)), string(decoded.AST()))
				got, err := json.Marshal(decoded.Eval(v.scope(t)))
				require.NoError(t, err)
				assert.JSONEq(t, string(v.Result), string(got))
			})
		}
	}
}

func FuzzParseExpr(f *testing.F) {
	files, err := filepath.Glob("testdata/expr/*.json")
	require.NoError(f, err)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(f, err)
		var vectors []exprVector
		require.NoError(f, json.Unmarshal(raw, &vectors))
		for _, v := range vectors {
			if v.Src != nil {
				f.Add(*v.Src)
			}
		}
	}
	scope := sdui.Scope{
		State: map[string]any{
			"a": 1.0, "b": "x", "tab": "log", "t": 1e9, "items": []any{1.0, "x"}, "n": 2.0,
			"showDone": false,
		},
		Env:   sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"},
		Field: func(id string) any { return "  " + id },
		Item:  map[string]any{"id": "t1", "at": 1e9},
		Now:   time.Unix(2e9, 0),
	}
	f.Fuzz(func(t *testing.T, src string) {
		parsed, err := sdui.ParseExpr(src)
		if err != nil {
			return
		}
		ast := parsed.AST()
		decoded, err := sdui.DecodeExpr(ast)
		require.NoError(t, err)
		assert.Equal(t, string(ast), string(decoded.AST()))
		assert.Equal(t, parsed.Eval(scope), decoded.Eval(scope))
	})
}
func compact(t *testing.T, raw json.RawMessage) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, json.Compact(&buf, raw))
	return buf.Bytes()
}
