// Command shopping is the shopping list service: the list in SQLite, an HTTP
// API and, later, a phone-friendly web app and MCP tools on top of it
// (ADR-0027).
//
//	shopping [serve]   run the HTTP API
//	shopping version
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/subpathdev/shopping/internal/config"
	"github.com/subpathdev/shopping/internal/httpapi"
	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/sqlite"
)

// version is set at build time.
var version = "dev"

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("unknown command %q (use serve or version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func serve(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := newApp(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer func() { _ = a.db.Close() }()
	return a.run(ctx)
}

// app holds the parts of the service.
type app struct {
	cfg config.Config
	log *slog.Logger
	db  sqlite.Store
	api http.Handler
}

func newApp(ctx context.Context, cfg config.Config, log *slog.Logger) (*app, error) {
	if err := os.MkdirAll(filepath.Dir(cfg.DBFile), 0o750); err != nil {
		return nil, fmt.Errorf("create the data directory: %w", err)
	}
	db, err := sqlite.Open(ctx, cfg.DBFile)
	if err != nil {
		return nil, err
	}
	var clock systemClock
	set := shopping.Settings{DefaultLanguage: cfg.DefaultLanguage, Location: cfg.Location}
	return &app{cfg: cfg, log: log, db: db, api: httpapi.New(shopping.NewService(db, clock, set), shopping.NewSync(db, clock, set), log)}, nil
}

// systemClock is the real time.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// run serves the API until ctx ends or the server fails.
func (a *app) run(ctx context.Context) error {
	srv := &http.Server{Addr: a.cfg.Addr, Handler: a.api, ReadHeaderTimeout: 10 * time.Second}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	a.log.Info("shopping started", "version", version, "addr", l.Addr().String(), "db", a.cfg.DBFile)
	errc := make(chan error, 1)
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- fmt.Errorf("serve: %w", err)
		}
	}()
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	// A change in progress should still finish.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	if serr := srv.Shutdown(shutdown); serr != nil {
		_ = srv.Close()
	}
	return err
}
