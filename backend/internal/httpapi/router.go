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

	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

func NewRouter(pool *pgxpool.Pool, geocoder geocode.Geocoder) http.Handler {
	oa := &ordersAPI{store: orders.NewStore(pool), geocoder: geocoder}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", healthHandler(pool))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", healthHandler(pool))
		r.Get("/geocode", oa.geocodeHandler)

		r.Route("/orders", func(r chi.Router) {
			r.Get("/", oa.list)
			r.Post("/", oa.create)
			r.Get("/{id}", oa.get)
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
