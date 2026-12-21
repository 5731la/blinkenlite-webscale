// blinkenlite-webscale server entrypoint.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/5731la/blinkenlite-webscale/internal/altcha"
	"github.com/5731la/blinkenlite-webscale/internal/api"
	"github.com/5731la/blinkenlite-webscale/internal/config"
	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/5731la/blinkenlite-webscale/internal/llm"
	"github.com/5731la/blinkenlite-webscale/internal/ratelimit"
	"github.com/5731la/blinkenlite-webscale/internal/sender"
	"github.com/5731la/blinkenlite-webscale/internal/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	static, err := web.Dist()
	if err != nil {
		log.Error("embed assets", "err", err)
		os.Exit(1)
	}

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer dbCancel()
	pool, err := db.Open(dbCtx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(dbCtx, pool); err != nil {
		log.Error("migrations", "err", err)
		os.Exit(1)
	}

	apiSrv := api.New(cfg, log, static)
	apiSrv.SetStore(db.NewStore(pool))

	mgr, mgrErr := sender.NewManager(cfg.BlinkenliteCLI, cfg.DataDir, cfg.MaxConcurrentSends, cfg.DeviceAddr)
	if mgrErr != nil {
		log.Warn("sender unavailable (device sends disabled)", "err", mgrErr)
	} else {
		defer mgr.Cleanup()
		apiSrv.SetSender(mgr)
	}

	altchaOpts := altcha.ConfigFromEnv(cfg.AltchaEnabled, cfg.AltchaPepper, int(cfg.AltchaMaxTime.Seconds()))
	apiSrv.SetAltcha(altcha.NewMiddleware(altchaOpts, log))

	// Per-IP rate limiter: 60 requests/min for mutating routes.
	rateLimiter := ratelimit.New(60, time.Minute)
	apiSrv.SetRateLimiter(rateLimiter)

	// LLM prompt-to-code generation (disabled unless configured via env).
	apiSrv.SetGenerator(llm.FromConfig(cfg.LLMEnabled, cfg.LLMEndpoint, cfg.LLMAPIKey, cfg.LLMModel))

	srv := &http.Server{
		Addr:              ":" + itoa(cfg.Port),
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("shutdown", "err", err)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
