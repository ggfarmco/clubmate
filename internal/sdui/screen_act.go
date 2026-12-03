package sdui

func (s *ScreenStore) Tree(key ScreenKey) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.instances[key]
	if in == nil || in.tree == nil {
		return nil, false
	}
	return in.tree.JSON(), true
}
