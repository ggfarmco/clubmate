package main

import "clubmate/plugins/internal/agentsapi"

func (l runtimeLimit) endedBy(s *agentsapi.Served) bool {
	return s != nil && s.Since.After(l.Since) && l.Limit.Stops(s.Model)
}

func (l runtimeLimit) over() bool {
	return l.endedBy(l.Served)
}

func (l runtimeLimit) keeps(next runtimeLimit) bool {
	if l.over() {
		return next.endedBy(l.Served)
	}
	return l.Until.After(next.Until) || l.same(next) || l.Until.Equal(next.Until) && next.Since.Before(l.Since)
}

func (l runtimeLimit) same(o runtimeLimit) bool {
	return l.Until.Equal(o.Until) && l.Limit.Same(o.Limit) && l.Since.Equal(o.Since)
}
