package macui_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func startGallery(t *testing.T, name, node string) *instance {
	t.Helper()
	app := appPath(t)
	in := &instance{t: t, name: name, dir: "/tmp/clubmate-test-" + name, cli: filepath.Join(app, "Contents", "Resources", "bin", "clubmate")}
	in.script(nil, "stop", name)
	t.Cleanup(func() {
		if out, err := in.script(nil, "stop", name); err != nil {
			t.Logf("stop %s: %v %s", name, err, out)
		}
	})
	out, err := in.script(nil, "start", name, app, "--", "-NSTreatUnknownArgumentsAsOpen", "NO", "--sdui-gallery", "--sdui-gallery-only", node)
	require.NoError(t, err, string(out))
	in.eventually(node+" is shown", func() bool { return in.snapshot().main().has(node) })
	return in
}

func TestHistoryKeysWorkFromThePictureAndFromTheListBelowIt(t *testing.T) {
	const heading = "gallery-paths#gallery-paths"
	in := startGallery(t, "macui-card-paths", "gallery-paths-keys")
	open := func() bool { return hasRole(in.snapshot().main().node(heading), "selected") }
	picked := func() bool {
		w := in.snapshot().main()
		return slices.ContainsFunc([]string{"1", "2", "3"}, func(card string) bool {
			return hasRole(w.node(heading+"/card:card"+card), "selected")
		})
	}

	in.pointer("click", "gallery-paths-lines#line")
	in.key("h")
	in.eventually("h in the list folds History", func() bool { return !open() })
	in.key("h")
	in.eventually("h opens it again", open)

	in.pointer("click", "gallery-paths", "--at", "440,334")
	in.key("right")
	in.eventually("right picks a visit", picked)
	in.key("esc")
	in.eventually("esc drops the pick", func() bool { return !picked() })
	in.key("h")
	in.eventually("h in the picture folds it", func() bool { return !open() })
}
