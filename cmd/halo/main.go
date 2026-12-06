package main

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/NotWaste/halo-go/internal/admin"
	"github.com/NotWaste/halo-go/internal/blog"
	"github.com/NotWaste/halo-go/internal/config"
	"github.com/NotWaste/halo-go/internal/server"
	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("halo exited", "err", err)
		os.Exit(1)
	}
}

// healthcheck probes /healthz on HALO_ADDR; used by Docker HEALTHCHECK (distroless has no curl).
func healthcheck() int {
	addr := os.Getenv("HALO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return err
	}
	// Dates read from the DB are wall-clock in db.timezone; make "now" and epoch conversions agree.
	loc, err := time.LoadLocation(cfg.DB.Timezone)
	if err != nil {
		return err
	}
	time.Local = loc
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(cfg.DB)
	if err != nil {
		return err
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	st := store.New(db)

	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := blog.New(startCtx, st)
	if err != nil {
		return err
	}
	published, err := st.CountPublished(startCtx)
	if err != nil {
		return err
	}
	renderer, err := theme.Load()
	if err != nil {
		return err
	}
	secret := []byte(cfg.Secret)
	if len(secret) == 0 {
		secret = make([]byte, 32)
		rand.Read(secret)
		log.Warn("HALO_SECRET not set; protected-post unlocks will not survive restarts")
	}
	srvc, err := server.New(b, renderer, server.Options{
		Admin:     admin.New(st, b, cfg.WorkDir, cfg.AdminHost, log),
		UploadDir: cfg.UploadDir(), Secret: secret, SecureCookies: cfg.SecureCookies,
		TrustedProxies: cfg.TrustedProxies,
		AdminHost:      cfg.AdminHost,
	}, log)
	if err != nil {
		return err
	}
	handler, err := srvc.Handler()
	if err != nil {
		return err
	}

	refreshCtx, stopRefresh := context.WithCancel(ctx)
	refreshed := make(chan struct{})
	go func() {
		defer close(refreshed)
		b.Refresh(refreshCtx, 30*time.Second, log)
	}()
	// The visit counter outlives the HTTP drain so in-flight views are flushed too.
	countCtx, stopCount := context.WithCancel(context.Background())
	counted := make(chan struct{})
	go func() {
		defer close(counted)
		if !cfg.DB.ReadOnly {
			b.CountVisits(countCtx, time.Minute, log)
		}
	}()
	defer func() {
		stopRefresh()
		<-refreshed
		stopCount()
		<-counted // final visit flush happens after Shutdown and before the DB pool closes
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	if cfg.AdminHost == "" {
		log.Warn("HALO_ADMIN_HOST is not set: the admin console shares the public origin, so scripts in posts or analytics snippets can reach the admin token")
	}
	log.Info("halo started", "addr", cfg.Addr, "db", cfg.DB.Host, "read_only", cfg.DB.ReadOnly,
		"work_dir", cfg.WorkDir, "published_posts", published)

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		stop() // a second signal now terminates immediately
		log.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			srv.Close()
			return err
		}
	}
	return nil
}
