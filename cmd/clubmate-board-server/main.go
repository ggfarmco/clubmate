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
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"clubmate/internal/boardserver"
)

const (
	shutdownTimeout = 10 * time.Second
	envOn           = "1"
)

var (
	version = "0.0.0-dev"

	errUsage = errors.New("usage: clubmate-board-server serve [-dir folder -url https://name -listen addr -behind-proxy] [-tls-cert file -tls-key file] | host-link [-dir folder -url https://name] | backup <file> [-dir folder] | restore <file> [-dir folder] | boards [-dir folder] | delete <board> [-dir folder]")
	errNoDir = errors.New("-dir is required")
	errTLS   = errors.New("-tls-cert and -tls-key go together")
)

type config struct {
	dir         string
	url         string
	listen      string
	behindProxy bool
	tlsCert     string
	tlsKey      string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "clubmate-board-server:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, logs io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	command, args := args[0], args[1:]
	name := ""
	switch command {
	case "serve", "host-link", "boards":
	case "backup", "restore", "delete":
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return errUsage
		}
		name, args = args[0], args[1:]
	default:
		return errUsage
	}
	cfg, err := readConfig(command, args)
	if err != nil {
		return err
	}
	logger := log.New(logs, "", 0)
	server, err := boardserver.Open(boardserver.Config{Dir: cfg.dir, URL: cfg.url, BehindProxy: cfg.behindProxy, Version: version, Log: logger})
	if err != nil {
		return err
	}
	return errors.Join(act(ctx, server, command, name, cfg, out, logger), server.Close())
}

func act(ctx context.Context, server *boardserver.Server, command, name string, cfg config, out io.Writer, logger *log.Logger) error {
	switch command {
	case "serve":
		return serve(ctx, server, cfg, logger)
	case "host-link":
		link, err := server.HostLink(ctx)
		if err != nil {
			return err
		}
		logger.Print("This link works once, for 24 hours. Paste it in Clubmate: Factory › Open a team link….")
		_, err = fmt.Fprintln(out, link)
		return err
	case "backup":
		return server.Backup(ctx, name)
	case "restore":
		if err := server.Restore(ctx, name); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "Restored. Each board opens again when its owner's Mac connects. Open links no longer work.")
		return err
	case "boards":
		return listBoards(ctx, server, out)
	}
	return server.DeleteBoard(ctx, name)
}

func serve(ctx context.Context, server *boardserver.Server, cfg config, logger *log.Logger) error {
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      4 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	srv.RegisterOnShutdown(server.EndStreams)
	errc := make(chan error, 1)
	go func() {
		if cfg.tlsCert != "" {
			errc <- srv.ListenAndServeTLS(cfg.tlsCert, cfg.tlsKey)
			return
		}
		errc <- srv.ListenAndServe()
	}()
	logger.Printf("clubmate-board-server %s listens on %s", version, cfg.listen)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func listBoards(ctx context.Context, server *boardserver.Server, out io.Writer) error {
	list, err := server.Boards(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "BOARD\tSTATE\tOWNER\tRECORDS\tSIZE\tLAST SEEN")
	for _, b := range list {
		state := b.State
		if b.Restored {
			state += ", closed until its owner connects"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%d\t%.1f MB\t%s\n", b.ID, state, b.Owner, b.Records, float64(b.Bytes)/(1<<20), b.LastSeen.Format(time.DateTime))
	}
	return table.Flush()
}

func readConfig(command string, args []string) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("clubmate-board-server "+command, flag.ContinueOnError)
	fs.StringVar(&cfg.dir, "dir", os.Getenv("BOARD_SERVER_DIR"), "folder of the database and the files (BOARD_SERVER_DIR)")
	fs.StringVar(&cfg.url, "url", os.Getenv("BOARD_SERVER_URL"), "address of this server, https://<name> (BOARD_SERVER_URL)")
	if command == "serve" {
		fs.StringVar(&cfg.listen, "listen", env("BOARD_SERVER_LISTEN", "127.0.0.1:8080"), "address to listen on (BOARD_SERVER_LISTEN)")
		fs.BoolVar(&cfg.behindProxy, "behind-proxy", os.Getenv("BOARD_SERVER_BEHIND_PROXY") == envOn, "take the address of a caller from X-Forwarded-For (BOARD_SERVER_BEHIND_PROXY=1)")
		fs.StringVar(&cfg.tlsCert, "tls-cert", os.Getenv("BOARD_SERVER_TLS_CERT"), "certificate file, for a server with no proxy (BOARD_SERVER_TLS_CERT)")
		fs.StringVar(&cfg.tlsKey, "tls-key", os.Getenv("BOARD_SERVER_TLS_KEY"), "key file of the certificate (BOARD_SERVER_TLS_KEY)")
	}
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	switch {
	case fs.NArg() > 0:
		return cfg, errUsage
	case cfg.dir == "":
		return cfg, errNoDir
	case (cfg.tlsCert == "") != (cfg.tlsKey == ""):
		return cfg, errTLS
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
