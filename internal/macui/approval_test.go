package macui_test

func (in *instance) alert() *window {
	for _, w := range in.snapshot().Windows {
		if w.Key && w.node("alert.detail") != nil {
			return &w
		}
	}
	return nil
}
