package main

import "testing"

func TestAPluginKeepsWhoAsked(t *testing.T) {
	r := newRepo(t)
	const head = "package main\n\nimport (\n\t\"context\"\n\n\t\"clubmate/pkg/pluginsdk\"\n)\n\nfunc look(ctx context.Context) context.Context {\n\treturn "
	r.write("plugins/cron/look.go", head+"context.Background()\n}\n")
	r.fails("plugins/cron/look.go:10: context.Background names nobody", "docs/code-structure.md")

	r.write("plugins/cron/look.go", head+"pluginsdk.AsPlugin(ctx, \"a look\")\n}\n")
	r.fails("plugins/cron/look.go:10: AsPlugin in look", "asPluginPlaces")

	r.write("plugins/cron/look.go", head+"pluginsdk.After(ctx)\n}\n")
	r.passes()

	r.write("plugins/backlog/top.go", head+"ctx\n}\n")
	r.fails("plugins/backlog/top.go:1: discussWays does not use AsPlugin any more")
}
