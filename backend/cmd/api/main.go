// Команда api запускает HTTP API сервиса доставки.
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

	"github.com/yerzat45/delivery/backend/internal/config"
	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/httpapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	if cfg.DGISKey == "" {
		slog.Warn("DGIS_API_KEY is not set: address check and order creation will return 503")
	}
	if cfg.DGISMapGLKey == "" {
		slog.Warn("DGIS_MAPGL_KEY is not set: dispatcher map is disabled")
	}
	geocoder := geocode.NewClient(cfg.DGISGeocoderURL, cfg.DGISKey, cfg.GeocoderCity)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewRouter(pool, httpapi.Deps{
			Geocoder: geocoder,
			Map:      httpapi.MapConfig{MapGLKey: cfg.DGISMapGLKey, City: cfg.GeocoderCity, Center: cfg.MapCenter},
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("api listening", "addr", cfg.HTTPAddr)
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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
