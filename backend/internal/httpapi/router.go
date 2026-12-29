// Package httpapi содержит HTTP-роутер и обработчики API.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// Deps — зависимости роутера.
type Deps struct {
	Geocoder geocode.Geocoder
	Map      MapConfig
	// Notifier — уведомления получателю при смене статуса; nil — без уведомлений.
	Notifier *notify.Notifier
}

func NewRouter(pool *pgxpool.Pool, deps Deps) http.Handler {
	oa := &ordersAPI{store: orders.NewStore(pool), geocoder: deps.Geocoder}
	ca := &couriersAPI{store: couriers.NewStore(pool)}
	cma := &courierAppAPI{orders: oa.store, couriers: ca.store, ordersAPI: oa}
	cfg := newConfigAPI(deps.Map, deps.Geocoder)
	if deps.Notifier != nil {
		oa.store.OnStatus = deps.Notifier.Enqueue
	}
	ta := &trackAPI{pool: pool, orders: oa.store}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", healthHandler(pool))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", healthHandler(pool))
		r.Get("/config", cfg.get)
		r.Get("/geocode", oa.geocodeHandler)

		r.Route("/orders", func(r chi.Router) {
			r.Get("/", oa.list)
			r.Post("/", oa.create)
			r.Get("/{id}", oa.get)
			r.Put("/{id}", oa.update)
			r.Get("/{id}/history", oa.history)
			r.Post("/{id}/status", oa.changeStatus)
			r.Get("/{id}/notifications", ta.notifications)
		})

		r.Route("/couriers", func(r chi.Router) {
			r.Get("/", ca.list)
			r.Post("/", ca.create)
			r.Patch("/{id}", ca.update)
		})

		// Публичное отслеживание для получателя (этап 5).
		r.Get("/track/{code}", ta.get)

		// Мобильная часть курьера (этап 4).
		r.Route("/courier/{courierId}", func(r chi.Router) {
			r.Get("/", cma.me)
			r.Get("/orders", cma.list)
			r.Post("/orders/{id}/status", cma.changeStatus)
		})
	})

	return r
}

func healthHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		resp := map[string]string{"status": "ok", "db": "ok"}
		code := http.StatusOK
		if err := pool.Ping(ctx); err != nil {
			resp = map[string]string{"status": "degraded", "db": "unavailable"}
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, resp)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
