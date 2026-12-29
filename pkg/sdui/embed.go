package sdui

const TypeScreen = "screen"

// Embed shows another screen in its place, on a subscription of its own. A screen that is shown so shows none itself.
func Embed(id, route string, params Params, fallback Node) Node {
	props := map[string]any{"route": route}
	if len(params) > 0 {
		props["params"] = params
	}
	return Node{Type: TypeScreen, ID: id, Props: props, Fallback: &fallback}
}
