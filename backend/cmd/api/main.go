// Команда api запускает HTTP API сервиса доставки.
package main

import (
	"context"
	"crypto/rand"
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

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/config"
	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/demo"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/httpapi"
	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/routing"
)

func main() {
	// "api healthcheck" — проверка для Docker HEALTHCHECK: в образе нет curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	// "api demo-seed" — демо-данные для проверки (DEMO_PASSWORD или -password); в образе нет go run.
	if len(os.Args) > 1 && os.Args[1] == "demo-seed" {
		if err := demoSeed(os.Args[2:]); err != nil {
			slog.Error("demo-seed", "err", err)
			os.Exit(1)
		}
		return
	}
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

	authSvc, err := newAuth(ctx, pool, cfg)
	if err != nil {
		return err
	}

	if cfg.DGISKey == "" {
		slog.Warn("DGIS_API_KEY is not set: address check and order creation will return 503")
	}
	if cfg.DGISMapGLKey == "" {
		slog.Warn("DGIS_MAPGL_KEY is not set: dispatcher map is disabled")
	}
	geocoder := geocode.NewClient(cfg.DGISGeocoderURL, cfg.DGISKey, cfg.GeocoderCity)
	// Расстояние до вручения — по дорогам через тот же ключ 2GIS; без ключа — по прямой.
	var router routing.Router
	if cfg.DGISKey != "" {
		router = routing.NewClient(cfg.DGISRoutingURL, cfg.DGISKey)
	}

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
			Auth:       authSvc,
			TrustProxy: cfg.TrustProxy,
			StaticDir:  cfg.StaticDir,
			Geocoder:   geocoder,
			Map:        httpapi.MapConfig{MapGLKey: cfg.DGISMapGLKey, City: cfg.GeocoderCity, Center: cfg.MapCenter},
			Notifier:   &notify.Notifier{PublicURL: cfg.PublicURL},
			Router:     router,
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

// newAuth готовит вход: ключ подписи JWT и первого диспетчера из ADMIN_LOGIN / ADMIN_PASSWORD.
func newAuth(ctx context.Context, pool *pgxpool.Pool, cfg config.Config) (*auth.Service, error) {
	secret := []byte(cfg.JWTSecret)
	if len(secret) == 0 {
		// Для локальной разработки: случайный ключ, токены сбрасываются при перезапуске.
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, err
		}
		slog.Warn("JWT_SECRET is not set: using a random key, all sessions end on restart")
	}
	svc, err := auth.NewService(pool, secret, cfg.JWTTTL)
	if err != nil {
		return nil, fmt.Errorf("JWT_SECRET: %w", err)
	}
	if cfg.AdminLogin != "" {
		created, err := svc.EnsureDispatcher(ctx, cfg.AdminLogin, cfg.AdminPassword, "Администратор")
		if err != nil {
			return nil, fmt.Errorf("ADMIN_LOGIN/ADMIN_PASSWORD: %w", err)
		}
		if created {
			slog.Info("dispatcher account created", "login", auth.NormalizeLogin(cfg.AdminLogin))
		}
	}
	return svc, nil
}

func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health:", resp.Status)
		return 1
	}
	return 0
}

// demoSeed создаёт демо-данные в базе из DATABASE_URL (см. internal/demo).
func demoSeed(args []string) error {
	fs := flag.NewFlagSet("demo-seed", flag.ExitOnError)
	password := fs.String("password", os.Getenv("DEMO_PASSWORD"), "пароль всех демо-учётных записей, от 8 символов (или DEMO_PASSWORD)")
	recipient := fs.String("recipient", "", "телефон получателя всех демо-заказов, +7XXXXXXXXXX (по умолчанию выдуманные номера)")
	_ = fs.Parse(args)
	if *recipient != "" {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, *recipient)
		if len(digits) == 11 && digits[0] == '8' {
			digits = "7" + digits[1:]
		}
		if len(digits) != 11 || digits[0] != '7' {
			return fmt.Errorf("телефон получателя — в виде +7XXXXXXXXXX: %q", *recipient)
		}
		*recipient = "+" + digits
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	var geo geocode.Geocoder
	if cfg.DGISKey != "" {
		geo = geocode.NewClient(cfg.DGISGeocoderURL, cfg.DGISKey, cfg.GeocoderCity)
	}
	created, err := demo.Seed(ctx, pool, *password, cfg.PublicURL, *recipient, geo, os.Stdout)
	if err == nil && !created {
		fmt.Println("Демо-данные уже есть, ничего не меняю.")
	}
	return err
}
