package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
)

type options struct {
	gitDir string
	base   string
	tree   string
	mapAt  string
	report bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, ".", os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, root string, args []string, stdout, stderr io.Writer) int {
	var o options
	flags := flag.NewFlagSet("archlint", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.gitDir, "git", "", "the git folder, for a working folder that has none")
	flags.StringVar(&o.base, "base", "", "the revision to compare with (default: the merge base of origin/main and HEAD)")
	flags.StringVar(&o.tree, "tree", "", "the revision to check (default: the working folder)")
	flags.StringVar(&o.mapAt, "map", "", "a module map of "+replayPlugin+" for a tree that has none")
	flags.BoolVar(&o.report, "report", false, "print the counts of each plugin as JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	problems, notes, err := lint(ctx, root, o, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "archlint:", err)
		return 2
	}
	for _, n := range notes {
		fmt.Fprintln(stdout, n)
	}
	for _, p := range problems {
		fmt.Fprintln(stderr, p)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

func lint(ctx context.Context, root string, o options, stdout io.Writer) ([]string, []string, error) {
	g := repository{root: root, dir: o.gitDir}
	var given []byte
	if o.mapAt != "" {
		raw, err := os.ReadFile(o.mapAt)
		if err != nil {
			return nil, nil, err
		}
		given = raw
	}
	all := o.report || slices.ContainsFunc(mechanics, func(m mechanic) bool { return m.blocks })
	var tree files
	var err error
	if o.tree == "" {
		tree, err = readFolder(root, all)
	} else {
		tree, err = g.read(ctx, o.tree, all)
	}
	if err != nil {
		return nil, nil, err
	}
	if o.report {
		counts, err := report(tree, given)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, json.NewEncoder(stdout).Encode(counts)
	}
	if o.base == "" {
		if o.base, err = g.mergeBase(ctx, cmp.Or(o.tree, "HEAD")); err != nil {
			return nil, nil, err
		}
	}
	base, err := g.read(ctx, o.base, all)
	if err != nil {
		return nil, nil, err
	}
	return compare(base, tree, given)
}
