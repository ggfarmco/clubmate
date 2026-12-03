package sdui

func (a *Adapter) Units() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.units)
}
