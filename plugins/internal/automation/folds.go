package automation

import "maps"

type Folds map[string]map[string]bool

func (f Folds) Set(workspace, id string, open bool) {
	if f[workspace] == nil {
		f[workspace] = map[string]bool{}
	}
	f[workspace][id] = open
}

func (f Folds) Of(workspace string) map[string]bool {
	return maps.Clone(f[workspace])
}
