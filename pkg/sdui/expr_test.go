package sdui_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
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

func TestExprOverALimitIsRefused(t *testing.T) {
	tests := []struct {
		name string
		src  string
		ast  string
	}{
		{name: "bytes", src: strings.Repeat(" ", 257)},
		{name: "nodes", src: "format('x'" + strings.Repeat(",1", 63) + ")"},
		{name: "depth", src: strings.Repeat("!", 16) + "true"},
		{name: "decoded depth", ast: strings.Repeat(`["!",`, 16) + "true" + strings.Repeat("]", 16)},
		{name: "decoded nodes", ast: `["format","x"` + strings.Repeat(",1", 63) + "]"},
		{name: "decoded bytes", ast: `"` + strings.Repeat("a", 16384) + `"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error
			if tt.src != "" {
				_, err = sdui.ParseExpr(tt.src)
			} else {
				_, err = sdui.DecodeExpr(json.RawMessage(tt.ast))
			}
			var exprErr *sdui.ExprError
			assert.ErrorAs(t, err, &exprErr)
		})
	}
}

func TestDecodeExprRefusesAnASTTheCoreWouldNotWrite(t *testing.T) {
	for name, ast := range map[string]string{
		"unknown operation":     `["*",1,2]`,
		"wrong operand count":   `["+",1]`,
		"wrong argument count":  `["len"]`,
		"object outside lit":    `{"a":1}`,
		"empty operation":       `[]`,
		"field without literal": `["field",["$","x"]]`,
		"unknown env name":      `["env","height"]`,
		"trailing data":         `1 2`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := sdui.DecodeExpr(json.RawMessage(ast))
			var exprErr *sdui.ExprError
			assert.ErrorAs(t, err, &exprErr)
		})
	}
}

func TestCheckRefusesAnUndeclaredName(t *testing.T) {
	scope := sdui.TypeScope{
		State:  map[string]sdui.ExprType{"tab": sdui.TypeString},
		Fields: map[string]sdui.ExprType{"title": sdui.TypeString},
	}
	for name, src := range map[string]string{
		"state":              "other == 'x'",
		"field":              "field('body') == 'x'",
		"item outside a row": "item.id == 'x'",
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := sdui.ParseExpr(src)
			require.NoError(t, err)
			assert.Error(t, parsed.Check(scope, sdui.TypeBool))
		})
	}

	parsed, err := sdui.ParseExpr("item.id == 'x' && tab == field('title')")
	require.NoError(t, err)
	scope.Item = true
	assert.NoError(t, parsed.Check(scope, sdui.TypeBool))
}

func TestCheckRefusesAWrongArgumentType(t *testing.T) {
	scope := sdui.TypeScope{State: map[string]sdui.ExprType{
		"tab": sdui.TypeString, "n": sdui.TypeNumber, "dyn": sdui.TypeAny,
	}}
	tests := []struct {
		src  string
		want sdui.ExprType
		ok   bool
	}{
		{"len(n)", sdui.TypeNumber, false},
		{"!tab", sdui.TypeBool, false},
		{"tab + n", sdui.TypeAny, false},
		{"n < tab", sdui.TypeBool, false},
		{"tab ? 1 : 2", sdui.TypeNumber, false},
		{"plural(n, 'a', n)", sdui.TypeString, false},
		{"tab", sdui.TypeBool, false},
		{"tab + 'x'", sdui.TypeString, true},
		{"dyn + n", sdui.TypeNumber, true},
		{"coalesce(dyn, 'x')", sdui.TypeString, true},
		{"len(tab) > 1 ? tab : 'x'", sdui.TypeString, true},
		{"format('{0}', n, tab)", sdui.TypeString, true},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			parsed, err := sdui.ParseExpr(tt.src)
			require.NoError(t, err)
			err = parsed.Check(scope, tt.want)
			if tt.ok {
				assert.NoError(t, err)
				return
			}
			assert.Error(t, err)
		})
	}
}

func TestEvalReadsGoValuesAndDropsNonFiniteNumbers(t *testing.T) {
	parsed, err := sdui.ParseExpr("a + b")
	require.NoError(t, err)
	assert.Equal(t, 5.0, parsed.Eval(sdui.Scope{State: map[string]any{"a": 2, "b": int64(3)}}))
	assert.Nil(t, parsed.Eval(sdui.Scope{State: map[string]any{"a": math.NaN(), "b": 1}}))
	assert.Nil(t, parsed.Eval(sdui.Scope{State: map[string]any{"a": math.Inf(1), "b": 1}}))

	list, err := sdui.ParseExpr("len(tags)")
	require.NoError(t, err)
	assert.Equal(t, 2.0, list.Eval(sdui.Scope{State: map[string]any{"tags": []string{"a", "b"}}}))
}

func TestDepsNameTheStateFieldsAndTick(t *testing.T) {
	parsed, err := sdui.ParseExpr("tab == 'a' || empty(field('title')) || ago(item.at) != b || tab == b")
	require.NoError(t, err)
	assert.Equal(t, sdui.ExprDeps{
		State:  []string{"b", "tab"},
		Fields: []string{"title"},
		Item:   true,
		Tick:   time.Second,
	}, parsed.Deps())
	assert.Equal(t, map[string]int{"empty": 1, "field": 1, "ago": 1}, parsed.Uses())

	plain, err := sdui.ParseExpr("1 + 1")
	require.NoError(t, err)
	assert.Equal(t, sdui.ExprDeps{}, plain.Deps())
	assert.Empty(t, plain.Uses())
}

func TestParseCacheReusesAParseAndEvictsTheOldest(t *testing.T) {
	cache := sdui.NewParseCache(2)
	first, err := cache.Parse("1")
	require.NoError(t, err)
	again, err := cache.Parse("1")
	require.NoError(t, err)
	assert.Same(t, first, again)

	_, err = cache.Parse("2")
	require.NoError(t, err)
	_, err = cache.Parse("3")
	require.NoError(t, err)
	reparsed, err := cache.Parse("1")
	require.NoError(t, err)
	assert.NotSame(t, first, reparsed)

	_, err = cache.Parse("1 +")
	assert.Error(t, err)
}

func TestFunctionsAreTheStartSet(t *testing.T) {
	var names []string
	for _, f := range sdui.Functions() {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{
		"field", "len", "empty", "contains", "trim", "coalesce", "format", "plural", "elapsed", "ago",
	}, names)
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

func TestSourceParsesBackToTheSameAST(t *testing.T) {
	files, err := filepath.Glob("testdata/expr/*.json")
	require.NoError(t, err)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		var vectors []exprVector
		require.NoError(t, json.Unmarshal(raw, &vectors))
		for _, v := range vectors {
			if v.Src == nil || v.Error != nil {
				continue
			}
			c, err := sdui.ParseExpr(*v.Src)
			if err != nil {
				continue
			}
			back, err := sdui.ParseExpr(c.Source())
			require.NoError(t, err, "%s: %s", v.Name, c.Source())
			assert.JSONEq(t, string(c.AST()), string(back.AST()), "%s: %s", v.Name, c.Source())
		}
	}
}
