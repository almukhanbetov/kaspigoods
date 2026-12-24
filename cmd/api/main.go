// Command api runs the KASPIGOODS REST API.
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
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/config"
	"kaspigoods/internal/db"
	"kaspigoods/internal/handler"
	"kaspigoods/internal/translate"
)

var version = "dev"

func main() {
	// "api healthcheck": проверка для Docker HEALTHCHECK в distroless-образе (без shell и curl).
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(os.Args[2:]))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Env == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.NewPool(ctx, cfg.DB, "kaspigoods-api")
	if err != nil {
		return err
	}
	defer pool.Close()

	tr, terr := translate.FromEnv(cfg.Translate.Provider, cfg.Translate.APIKey, cfg.Translate.BaseURL)
	if terr != nil {
		log.Info("machine translation disabled", "reason", terr.Error())
	}
	srv := &http.Server{
		Addr: cfg.HTTP.Addr,
		Handler: handler.NewRouter(pool, version, log, handler.Options{
			BootstrapToken: cfg.AdminBootstrapToken,
			PublicRead:     cfg.HTTP.PublicRead,
			MaxUploadBytes: cfg.HTTP.MaxUploadMB << 20,
			SessionTTL:     cfg.HTTP.SessionTTL,
			SessionIdle:    cfg.HTTP.SessionIdle,
			SecureCookies:  cfg.Env == "production",
			Translator:     tr,
		}),
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTP.Addr, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	log.Info("api shutting down")
	return srv.Shutdown(shutdownCtx)
}

// healthcheck запрашивает /health/ready локального процесса и возвращает код выхода 0 при HTTP 200.
// Адрес берётся из аргумента или из HTTP_ADDR (порт), конфигурация и база данных не загружаются.
func healthcheck(args []string) int {
	url := ""
	if len(args) > 0 {
		url = args[0]
	} else {
		addr := os.Getenv("HTTP_ADDR")
		if addr == "" {
			addr = ":8088"
		}
		_, port, err := net.SplitHostPort(addr)
		if err != nil || port == "" {
			port = "8088"
		}
		url = "http://127.0.0.1:" + port + "/health/ready"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}
