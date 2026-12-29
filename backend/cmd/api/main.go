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
	"github.com/yerzat45/delivery/backend/internal/notify"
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

	chatapp := &notify.ChatApp{
		BaseURL:   cfg.ChatAppURL,
		Email:     cfg.ChatAppEmail,
		Password:  cfg.ChatAppPassword,
		AppID:     cfg.ChatAppAppID,
		LicenseID: cfg.ChatAppLicenseID,
		Messenger: cfg.ChatAppMessenger,
	}
	if !chatapp.Configured() {
		slog.Warn("ChatApp is not configured (CHATAPP_EMAIL, CHATAPP_PASSWORD, CHATAPP_APP_ID, CHATAPP_LICENSE_ID): WhatsApp notifications are skipped")
	}
	if cfg.PublicURL == "" {
		slog.Warn("PUBLIC_URL is not set: notifications go without a tracking link")
	}
	// У воркера свой контекст: при любом выходе из run он останавливается до закрытия пула БД.
	worker := &notify.Worker{Pool: pool, Sender: chatapp}
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewRouter(pool, httpapi.Deps{
			Geocoder: geocoder,
			Map:      httpapi.MapConfig{MapGLKey: cfg.DGISMapGLKey, City: cfg.GeocoderCity, Center: cfg.MapCenter},
			Notifier: &notify.Notifier{PublicURL: cfg.PublicURL},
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
