// Command shopping is the shopping list service: the list in SQLite, an HTTP
// API and the phone web app (PWA) on one port and the MCP tools on another
// (ADR-0027, ADR-0028).
//
//	shopping [serve]   run both endpoints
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

	"github.com/subpathdev/shopping/internal/auth"
	"github.com/subpathdev/shopping/internal/config"
	"github.com/subpathdev/shopping/internal/httpapi"
	"github.com/subpathdev/shopping/internal/mcpserver"
	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/sqlite"
	"github.com/subpathdev/shopping/internal/webapp"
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
	mcp http.Handler
	// retention deletes archived items that are due (ADR-0029).
	retention shopping.Retention
	sessions  auth.SessionStore
	clock     shopping.Clock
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
	web, err := webapp.Handler()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("web app: %w", err)
	}
	svc := shopping.NewService(db, clock, set)
	accounts := shopping.NewAccounts(db, clock, nil)
	root := http.NewServeMux()
	mcpRoot := http.NewServeMux()
	var identifyAPI, identifyMCP func(http.Handler) http.Handler
	switch cfg.AuthMode {
	case "dev":
		log.Warn("AUTH_MODE=dev: every call is made as one fixed account; never use this in the lab")
		dev := shopping.Identity{Subject: cfg.DevSubject, Name: cfg.DevName}
		identifyAPI = func(h http.Handler) http.Handler { return auth.Dev(accounts, dev, log, h) }
		identifyMCP = identifyAPI
	default:
		login, err := auth.NewOIDC(cfg.OIDC, accounts, db, clock, log)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		mcpAuth, err := auth.NewMCP(cfg.MCP, accounts, log)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		root.Handle("/auth/", login.Handler())
		identifyAPI, identifyMCP = login.Session, mcpAuth.Middleware
		log.Info("login configured", "config", cfg.String())
	}
	// The API and /healthz are the API's; everything else is the web app.
	api := httpapi.New(svc, shopping.NewSync(db, clock, set), accounts, log)
	root.Handle("/api/", identifyAPI(api))
	root.Handle("/healthz", api)
	root.Handle("/", web)
	mcpHandler := mcpserver.New(svc, version, log).Handler()
	mcpRoot.Handle("/mcp", identifyMCP(mcpHandler))
	mcpRoot.Handle("/healthz", mcpHandler)
	return &app{
		cfg: cfg, log: log, db: db,
		api: root, mcp: mcpRoot,
		retention: shopping.NewRetention(db, clock), sessions: db, clock: clock,
	}, nil
}

// systemClock is the real time.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// run serves both endpoints until ctx ends or one of them fails.
func (a *app) run(ctx context.Context) error {
	servers := []*http.Server{
		{Addr: a.cfg.Addr, Handler: a.api, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second},
		// No WriteTimeout here: MCP answers may be streams.
		{Addr: a.cfg.MCPAddr, Handler: a.mcp, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second},
	}
	errc := make(chan error, len(servers))
	for _, srv := range servers {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
		if err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		a.log.Info("listening", "addr", l.Addr().String())
		go func() {
			if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("serve %s: %w", srv.Addr, err)
			}
		}()
	}
	go a.purgeLoop(ctx)
	a.log.Info("shopping started", "version", version, "api_addr", a.cfg.Addr, "mcp_addr", a.cfg.MCPAddr, "db", a.cfg.DBFile)
	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	// A change in progress should still finish. Open event streams never
	// become idle, so close what is left.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	for _, srv := range servers {
		if serr := srv.Shutdown(shutdown); serr != nil {
			a.log.Warn("shutdown", "addr", srv.Addr, "err", serr.Error())
			_ = srv.Close()
		}
	}
	return err
}

// purgeLoop deletes archived items older than 30 days, at start and then every
// hour, until ctx ends. The count goes into a log line.
func (a *app) purgeLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := a.retention.Purge(ctx); err != nil {
			a.log.Error("purge of archived items failed", "err", err.Error())
		} else if n > 0 {
			a.log.Info("archived items deleted", "count", n)
		}
		if _, err := a.sessions.DeleteExpiredSessions(ctx, a.clock.Now()); err != nil {
			a.log.Error("purge of expired sessions failed", "err", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
