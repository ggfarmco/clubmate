package environ

import (
	"slices"
	"strings"
)

func Drop(env []string, names ...string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

func WithPathDir(env []string, dir string) []string {
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	if i < 0 {
		return append(env, "PATH="+dir)
	}
	if slices.Contains(strings.Split(strings.TrimPrefix(env[i], "PATH="), ":"), dir) {
		return env
	}
	env[i] = "PATH=" + dir + ":" + strings.TrimPrefix(env[i], "PATH=")
	return env
}
