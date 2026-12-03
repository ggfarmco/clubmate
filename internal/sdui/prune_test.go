package sdui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func prune(t *testing.T, tree string, env sdui.Env, caps *internalsdui.Caps) string {
	t.Helper()
	k, err := sdui.IndexKeyed([]byte(tree))
	require.NoError(t, err)
	return string(internalsdui.ForEnv(k, env, caps).JSONWithoutAutoIDs())
}

func TestForEnvKeepsTheMatchingBranch(t *testing.T) {
	tree := `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"text","id":"a","props":{"text":"A"},"when":{"width":"compact"}},
		{"type":"text","id":"b","props":{"text":"B"},"when":{"width":"regular","input":"touch"}},
		{"type":"text","id":"c","props":{"text":"C"},"when":{"input":"pointer"}}]}`

	got := prune(t, tree, sdui.Env{Width: "regular", Input: "touch"}, nil)

	assert.JSONEq(t, `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"text","id":"b","props":{"text":"B"}}]}`, got)
}

func TestForEnvUsesFallbackForAnUnknownType(t *testing.T) {
	tree := `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"graph","id":"g","fallback":{"type":"text","props":{"text":"No graph"}}},
		{"type":"flow","id":"f"},
		{"type":"text","id":"t","props":{"text":"T"}}]}`
	caps := &internalsdui.Caps{Nodes: map[string]int{"stack": 1, "text": 1}}

	got := prune(t, tree, sdui.Env{}, caps)

	assert.JSONEq(t, `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"text","id":"g","props":{"text":"No graph"}},
		{"type":"text","id":"f","props":{"style":"muted","text":"Open on the Mac"}},
		{"type":"text","id":"t","props":{"text":"T"}}]}`, got)
}

func TestForEnvShowsThePlaceholderWhenTheClientLacksText(t *testing.T) {
	tree := `{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","id":"t","props":{"text":"T"}}]}`

	got := prune(t, tree, sdui.Env{}, &internalsdui.Caps{})

	assert.JSONEq(t, `{"type":"text","props":{"style":"muted","text":"Open on the Mac"}}`, got)
}

func TestForEnvDropsAnExpressionWithAFunctionTheClientLacks(t *testing.T) {
	tree := `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"text","id":"age","props":{"text":"-"},"bind":{"text":["ago",["$","t"]],"tone":["$","tone"]},"showIf":["empty",["$","t"]]},
		{"type":"button","id":"go","props":{"label":"Go"},"on":{"tap":{"do":"event","action":"go","value":{"since":{"$x":["elapsed",["$","t"]]}}}}},
		{"type":"text","id":"hide","props":{"text":"x"},"showIf":["ago",["$","t"]],"fallback":{"type":"text","props":{"text":"y"}}}]}`
	caps := &internalsdui.Caps{Nodes: map[string]int{"stack": 1, "text": 1, "button": 1}, Expr: 1, Fns: map[string]int{"empty": 1}}

	got := prune(t, tree, sdui.Env{}, caps)

	assert.JSONEq(t, `{"type":"stack","props":{"direction":"vertical"},"children":[
		{"type":"text","id":"age","props":{"text":"-"},"bind":{"tone":["$","tone"]},"showIf":["empty",["$","t"]]},
		{"type":"button","id":"go","props":{"label":"Go","disabled":true}},
		{"type":"text","id":"hide","props":{"text":"y"}}]}`, got)
}
