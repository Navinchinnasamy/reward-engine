// Command rewardengine runs the reward rule engine API and dashboard.
//
//	rewardengine [-config config.yaml] [serve|migrate|seed|check|version]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"rewardengine/internal/app"
	"rewardengine/internal/config"
	"rewardengine/internal/service"
	"rewardengine/internal/web"
)

func main() {
	cfgPath := flag.String("config", os.Getenv("RE_CONFIG"), "path to a YAML config file (optional; RE_* environment variables override it)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: rewardengine [-config file] [serve|migrate|seed|check|version]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	cmd := "serve"
	if flag.NArg() > 0 {
		cmd = flag.Arg(0)
	}
	if cmd == "version" {
		fmt.Println(app.Version)
		return
	}
	cfg, err := config.Load(*cfgPath, os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	log := newLogger(cfg.Log)
	slog.SetDefault(log)
	if err := run(cmd, cfg, log); err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func newLogger(c config.LogConfig) *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(strings.ToUpper(c.Level)))
	opts := &slog.HandlerOptions{Level: lvl}
	if c.Format == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

func run(cmd string, cfg config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "migrate":
		cfg.Database.AutoMigrate = true
		cfg.Demo.Seed = false
		a, err := app.Build(ctx, cfg, log, nil)
		if err != nil {
			return err
		}
		a.Close()
		log.Info("migrations up to date", "driver", cfg.Database.Driver)
		return nil
	case "seed":
		a, err := app.Build(ctx, cfg, log, nil)
		if err != nil {
			return err
		}
		defer a.Close()
		n, err := service.SeedDemo(ctx, a.Campaigns, time.Now(), a.Loc)
		log.Info("demo seed", "added", n)
		return err
	case "check":
		a, err := app.Build(ctx, cfg, log, nil)
		if err != nil {
			return err
		}
		a.Close()
		fmt.Println("configuration, database and Redis are OK")
		return nil
	case "serve":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	log.Info("starting", "version", app.Version, "config", cfg.Redacted())
	a, err := app.Build(ctx, cfg, log, web.FS())
	if err != nil {
		return err
	}
	defer a.Close()
	a.RunBackground(ctx)

	srv := &http.Server{Addr: cfg.Server.Addr, Handler: a.Handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: cfg.Server.ReadTimeout, WriteTimeout: cfg.Server.WriteTimeout, IdleTimeout: 120 * time.Second}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Server.Addr, "mode", cfg.Mode, "database", cfg.Database.Driver, "redis", cfg.Redis.Enabled)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}
	sctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(sctx)
}
