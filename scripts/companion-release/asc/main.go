package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
)

const usage = `usage: asc [-store FILE] [-shots DIR] [plan | apply | build NUMBER | submit | status | get PATH]

plan          read App Store Connect and print what apply would change (default)
apply         create the version in the store file if it is missing, then write the store
              texts, categories, age rating, review details, price, availability and screenshots
build NUMBER  attach the processed iOS build NUMBER to the version in the store file
submit        submit the version in the store file for App Review; prints the blockers
              when App Store Connect refuses it
status        print the iOS versions and the review submissions with their states
get PATH      print the raw JSON of a GET request, for example /v1/apps

env: ASC_KEY_PATH, ASC_KEY_ID, ASC_ISSUER_ID (API key);
     ASC_CONTACT_FIRST, ASC_CONTACT_LAST, ASC_CONTACT_PHONE, ASC_CONTACT_EMAIL (App Review contact)
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "asc:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) error {
	flags := flag.NewFlagSet("asc", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(flags.Output(), usage) }
	storePath := flags.String("store", "scripts/companion-release/store.json", "store texts")
	shotsDir := flags.String("shots", "scripts/companion-release/screenshots", "screenshot folder with iphone/ and ipad/")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cmd := flags.Args()
	if len(cmd) == 0 {
		cmd = []string{"plan"}
	}
	keyPath, keyID, issuer := os.Getenv("ASC_KEY_PATH"), os.Getenv("ASC_KEY_ID"), os.Getenv("ASC_ISSUER_ID")
	if keyPath == "" || keyID == "" || issuer == "" {
		return errors.New("ASC_KEY_PATH, ASC_KEY_ID and ASC_ISSUER_ID are required")
	}
	tokens, err := newTokenSource(keyPath, keyID, issuer)
	if err != nil {
		return err
	}
	c := newClient(tokens)
	if cmd[0] == "get" && len(cmd) == 2 {
		data, err := c.raw(ctx, cmd[1])
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	s, err := loadStore(*storePath)
	if err != nil {
		return err
	}
	p := &planner{c: c, s: s, shotsDir: *shotsDir, contact: contactFromEnv()}
	switch {
	case cmd[0] == "plan" && len(cmd) == 1:
		if err := p.build(ctx, false); err != nil {
			return err
		}
		p.print(w)
		return nil
	case cmd[0] == "apply" && len(cmd) == 1:
		if err := p.build(ctx, true); err != nil {
			return err
		}
		p.print(w)
		return p.apply(ctx, w)
	case cmd[0] == "build" && len(cmd) == 2:
		return runBuild(ctx, p, cmd[1], w)
	case cmd[0] == "submit" && len(cmd) == 1:
		return runSubmit(ctx, p, w)
	case cmd[0] == "status" && len(cmd) == 1:
		return runStatus(ctx, p, w)
	}
	fmt.Fprint(os.Stderr, usage)
	return errors.New("unknown command")
}
