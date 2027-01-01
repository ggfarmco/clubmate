package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/apns"
)

const (
	pushRate        = 10
	pushBurst       = 50
	shutdownTimeout = 10 * time.Second
)

var (
	errUsage     = errors.New("usage: clubmate-push-relay [-listen addr -key file -key-id id -team-id id -tokens file -admins file -bans file -reports dir -devices file -tickets file -signup on|off -metrics dir -metrics-quota MiB] | token add|rm <name> -tokens file | token ls -tokens file | admin add|rm <name> -admins file | admin ls -admins file | stats -tokens file [-devices file] [-metrics dir]")
	errNoKey     = errors.New("-key is required")
	errNoKeyID   = errors.New("-key-id is required unless the key file is named AuthKey_<KEYID>.p8")
	errNoTeamID  = errors.New("-team-id is required")
	errNoTokens  = errors.New("-tokens is required")
	errNoAdmins  = errors.New("-admins is required")
	errBadSignup = errors.New("-signup must be on or off")
	errSignupMem = errors.New("-signup on needs a -devices file: a self-signed Mac must keep its device set over a restart")

	macTokens = tokenFile{
		command: "token",
		flag:    "tokens",
		env:     "PUSH_RELAY_TOKENS",
		usage:   "Mac tokens file (PUSH_RELAY_TOKENS)",
		missing: errNoTokens,
	}
	adminTokens = tokenFile{
		command: "admin",
		flag:    "admins",
		env:     "PUSH_RELAY_ADMINS",
		usage:   "admin tokens file (PUSH_RELAY_ADMINS)",
		missing: errNoAdmins,
	}
)

type config struct {
	listen  string
	key     string
	keyID   string
	teamID  string
	tokens  string
	admins  string
	bans    string
	reports string
	devices string
	tickets string
	signup  string
	metrics string
	quota   int64
}

type tokenFile struct {
	command string
	flag    string
	env     string
	usage   string
	missing error
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "clubmate-push-relay:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case macTokens.command:
			return tokenCommand(macTokens, args[1:], out)
		case adminTokens.command:
			return tokenCommand(adminTokens, args[1:], out)
		case "stats":
			return statsCommand(args[1:], time.Now(), out)
		}
	}
	return serve(args)
}

func serve(args []string) error {
	var cfg config
	fs := flag.NewFlagSet("clubmate-push-relay", flag.ContinueOnError)
	fs.StringVar(&cfg.listen, "listen", env("PUSH_RELAY_LISTEN", ":8000"), "address to listen on (PUSH_RELAY_LISTEN)")
	fs.StringVar(&cfg.key, "key", env("PUSH_RELAY_KEY", ""), "APNs auth key AuthKey_<KEYID>.p8 (PUSH_RELAY_KEY)")
	fs.StringVar(&cfg.keyID, "key-id", env("PUSH_RELAY_KEY_ID", ""), "APNs key id, default from the key file name (PUSH_RELAY_KEY_ID)")
	fs.StringVar(&cfg.teamID, "team-id", env("PUSH_RELAY_TEAM_ID", ""), "Apple Developer team id (PUSH_RELAY_TEAM_ID)")
	fs.StringVar(&cfg.tokens, "tokens", env("PUSH_RELAY_TOKENS", ""), "Mac tokens file (PUSH_RELAY_TOKENS)")
	fs.StringVar(&cfg.admins, "admins", env("PUSH_RELAY_ADMINS", ""), "admin tokens file for the reports API (PUSH_RELAY_ADMINS)")
	fs.StringVar(&cfg.bans, "bans", env("PUSH_RELAY_BANS", ""), "banned report keys and IPs (PUSH_RELAY_BANS)")
	fs.StringVar(&cfg.reports, "reports", env("PUSH_RELAY_REPORTS", "reports"), "problem reports directory (PUSH_RELAY_REPORTS)")
	fs.StringVar(&cfg.devices, "devices", env("PUSH_RELAY_DEVICES", ""), "device tokens each Mac registered, unset keeps them in memory (PUSH_RELAY_DEVICES)")
	fs.StringVar(&cfg.tickets, "tickets", env("PUSH_RELAY_TICKETS", ""), "device tickets of the tunnel, default tickets.json next to -devices; unset with no -devices keeps them in memory (PUSH_RELAY_TICKETS)")
	fs.StringVar(&cfg.signup, "signup", env("PUSH_RELAY_SIGNUP", "on"), "self sign-up of Macs at POST /v1/macs, on or off (PUSH_RELAY_SIGNUP)")
	fs.StringVar(&cfg.metrics, "metrics", env("PUSH_RELAY_METRICS", ""), "speed days of the Macs that agreed to send them, default metrics/ next to -devices; unset with no -devices turns the routes off (PUSH_RELAY_METRICS)")
	fs.Int64Var(&cfg.quota, "metrics-quota", metricsQuotaMiB, "most MiB of -metrics on disk")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if cfg.signup != "on" && cfg.signup != "off" {
		return errBadSignup
	}
	if cfg.signup == "on" && cfg.devices == "" {
		return errSignupMem
	}
	if cfg.tickets == "" && cfg.devices != "" {
		cfg.tickets = filepath.Join(filepath.Dir(cfg.devices), "tickets.json")
	}
	cfg.metrics = metricsDir(cfg.metrics, cfg.devices)
	client, err := cfg.apnsClient()
	if err != nil {
		return err
	}
	if cfg.tokens == "" {
		return errNoTokens
	}
	toks, err := loadTokens(cfg.tokens)
	if err != nil {
		return err
	}
	toks.recheck = recheckTokens
	var admins *tokens
	if cfg.admins != "" {
		if admins, err = loadTokens(cfg.admins); err != nil {
			return err
		}
	}
	b, err := loadBans(cfg.bans)
	if err != nil {
		return err
	}
	reports, err := openStore(cfg.reports, reportQuota, anonReportQuota)
	if err != nil {
		return err
	}
	devices, err := loadBindings(cfg.devices)
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "", 0)
	if cfg.devices == "" {
		logger.Printf("no -devices file: registered device tokens are lost on restart")
	}
	r := &relay{
		tokens:     toks,
		devices:    devices,
		apns:       client,
		limiter:    newLimiter(pushRate, pushBurst, time.Now),
		log:        logger,
		admins:     admins,
		bans:       b,
		reports:    reports,
		limits:     newReportLimits(time.Now),
		seen:       newReplayCache(),
		senders:    newSenderIDs(),
		uploads:    make(chan struct{}, maxUploads),
		macUploads: make(chan struct{}, maxMacUploads),
		active:     newInflight(),
		grace:      minTransfer,
		now:        time.Now,
	}
	if cfg.signup == "on" {
		r.signup = newSignupLimits(time.Now)
	}
	if cfg.metrics != "" {
		if r.metrics, err = openMetrics(cfg.metrics, cfg.quota<<20); err != nil {
			return err
		}
		r.metricsLimits = newMetricsLimits(time.Now)
	}
	tun, err := tunnelrelay.New(r.tunnelConfig(cfg.tickets))
	if err != nil {
		return err
	}
	r.tunnel = tun.Handler()
	r.tun = tun
	if cfg.tickets == "" {
		logger.Printf("no -tickets file: tunnel device tickets are lost on restart")
	}
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           r.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	srv.RegisterOnShutdown(tun.Shutdown)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	errc := make(chan error, 1)
	go func() {
		errc <- srv.ListenAndServe()
	}()
	go r.sweepEvery(ctx, sweepInterval)
	logger.Printf("listening on %s", cfg.listen)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	r.sweepTokens(r.now())
	return err
}

func tokenCommand(file tokenFile, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	sub, rest := args[0], args[1:]
	var name string
	if sub != "ls" {
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return errUsage
		}
		name, rest = rest[0], rest[1:]
	}
	fs := flag.NewFlagSet(file.command+" "+sub, flag.ContinueOnError)
	path := fs.String(file.flag, env(file.env, ""), file.usage)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errUsage
	}
	if *path == "" {
		return file.missing
	}
	switch sub {
	case "add":
		token, err := addToken(*path, name)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, token)
		return err
	case "rm":
		return removeToken(*path, name)
	case "ls":
		names, err := tokenNames(*path)
		if err != nil {
			return err
		}
		for _, n := range names {
			if _, err := fmt.Fprintln(out, n); err != nil {
				return err
			}
		}
		return nil
	}
	return errUsage
}

func (c config) apnsClient() (*apns.Client, error) {
	if c.key == "" {
		return nil, errNoKey
	}
	raw, err := os.ReadFile(c.key)
	if err != nil {
		return nil, err
	}
	key, err := apns.ParseKey(raw)
	if err != nil {
		return nil, err
	}
	keyID := c.keyID
	if keyID == "" {
		keyID = apns.KeyIDFromPath(c.key)
	}
	if keyID == "" {
		return nil, errNoKeyID
	}
	if c.teamID == "" {
		return nil, errNoTeamID
	}
	return apns.NewClient(key, keyID, c.teamID), nil
}

func metricsDir(dir, devices string) string {
	if dir != "" || devices == "" {
		return dir
	}
	return filepath.Join(filepath.Dir(devices), "metrics")
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
