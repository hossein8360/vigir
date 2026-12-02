package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/api"
	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/gitops"
	"github.com/hossein8360/vigir/internal/probe"
	"github.com/hossein8360/vigir/internal/scheduler"
	"github.com/hossein8360/vigir/internal/storage"
	"github.com/hossein8360/vigir/web"
)

var version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "serve":
		if err := runServe(os.Args[2:]); err != nil {
			log.Fatalf("vigir serve: %v", err)
		}
	case "probe":
		if err := runProbe(os.Args[2:]); err != nil {
			log.Fatalf("vigir probe: %v", err)
		}
	case "version", "--version", "-v":
		fmt.Printf("vigir %s\n", version)
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println("vigir - ultra-lightweight service and infrastructure uptime monitor")
	fmt.Println("")
	fmt.Println("Usage:")
	fmt.Println("  vigir serve [--listen :8080] [--data-dir ./data] [--config /config/monitors.yaml] [--retention-days 30]")
	fmt.Println("  vigir probe --server https://vigir.example.com --token <probe_token> --region eu-central")
	fmt.Println("  vigir version")
}

func runProbe(args []string) error {
	cfg, err := probe.ParseFlags(args, version)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	agent := probe.NewAgent(cfg)
	return agent.Run(ctx)
}

func runServe(args []string) error {
	cfg, err := config.ParseFlags(args)
	if err != nil {
		return err
	}

	dbPath := filepath.Join(cfg.DataDir, "vigir.db")
	store, err := storage.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()

	spaFS, err := web.DistFS()
	if err != nil {
		return fmt.Errorf("load embedded web assets: %w", err)
	}

	hub := scheduler.NewHub()
	alertEngine := alert.NewEngine(store)
	authSvc := auth.NewService(store, cfg.SessionTTL, cfg.InsecureCookies)
	sched := scheduler.New(cfg, store, alertEngine, hub)
	srv := api.NewServer(cfg, version, store, authSvc, alertEngine, sched, hub, spaFS)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.ConfigFile != "" {
		if err := gitops.Watch(ctx, store, cfg.ConfigFile, sched.NotifyChanged); err != nil {
			return fmt.Errorf("gitops config: %w", err)
		}
	}

	sched.Start(ctx)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("vigir %s listening on %s (data-dir=%s)", version, cfg.ListenAddr, cfg.DataDir)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		stop()
		sched.Wait()
		return err
	case <-ctx.Done():
		log.Println("shutting down vigir gracefully...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		sched.Wait()
		return nil
	}
}
