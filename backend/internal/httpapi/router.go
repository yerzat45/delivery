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

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/orders"
	"github.com/yerzat45/delivery/backend/internal/routing"
)

// Deps — зависимости роутера.
type Deps struct {
	// Auth — вход и проверка токенов; обязателен.
	Auth     *auth.Service
	Geocoder geocode.Geocoder
	Map      MapConfig
	// Notifier — уведомления получателю при смене статуса; nil — без уведомлений.
	Notifier *notify.Notifier
	// TrustProxy — доверять X-Forwarded-For / X-Real-IP (только за своим обратным прокси).
	TrustProxy bool
	// StaticDir — каталог собранного frontend; если задан, API раздаёт и приложение.
	StaticDir string
	// Router — маршрут по дорогам (2GIS) для расстояния до вручения; nil — расстояние по прямой.
	Router routing.Router
}

func NewRouter(pool *pgxpool.Pool, deps Deps) http.Handler {
	if deps.Auth == nil {
		panic("httpapi: Deps.Auth is required")
	}
	oa := &ordersAPI{store: orders.NewStore(pool), geocoder: deps.Geocoder}
	ca := &couriersAPI{store: couriers.NewStore(pool)}
	cma := &courierAppAPI{orders: oa.store, couriers: ca.store, ordersAPI: oa}
	live := &liveAPI{couriers: ca.store, estimator: &routing.Estimator{Router: deps.Router}}
	cla := &clientAppAPI{ordersAPI: oa, live: live}
	cl := &clientsAPI{auth: deps.Auth}
	cfg := newConfigAPI(deps.Map, deps.Geocoder)
	if deps.Notifier != nil {
		oa.store.OnStatus = deps.Notifier.Enqueue
	}
	ta := &trackAPI{pool: pool, orders: oa.store, live: live}
	aa := newAuthAPI(deps.Auth)
	dispatcherOnly := deps.Auth.Middleware(authError, auth.RoleDispatcher)
	courierOnly := deps.Auth.Middleware(authError, auth.RoleCourier)
	clientOnly := deps.Auth.Middleware(authError, auth.RoleClient)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	if deps.TrustProxy {
		r.Use(middleware.RealIP)
	}
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	r.Get("/health", healthHandler(pool))

	r.Route("/api", func(r chi.Router) {
		r.Use(noStore)

		// Публично: здоровье, вход, отслеживание для получателя, настройки карты (ключ MapGL и так виден в браузере).
		r.Get("/health", healthHandler(pool))
		r.Get("/config", cfg.get)
		r.Post("/auth/login", aa.login)
		r.Post("/auth/register", aa.register)
		r.Get("/track/{code}", ta.get)

		r.With(deps.Auth.Middleware(authError)).Get("/auth/me", aa.me)
		// Проверка адреса в 2GIS — в формах диспетчера и клиента.
		r.With(deps.Auth.Middleware(authError, auth.RoleDispatcher, auth.RoleClient)).Get("/geocode", oa.geocodeHandler)

		// Диспетчерская.
		r.Group(func(r chi.Router) {
			r.Use(dispatcherOnly)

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
				r.Get("/locations", ca.locations)
				r.Post("/", ca.create)
				r.Patch("/{id}", ca.update)
				r.Put("/{id}/password", aa.setCourierPassword)
			})

			r.Get("/clients", cl.list)
		})

		// Мобильная часть курьера: курьер — из токена.
		r.Route("/courier", func(r chi.Router) {
			r.Use(courierOnly)
			r.Get("/", cma.me)
			r.Get("/orders", cma.list)
			r.Get("/orders/available", cma.available)
			r.Post("/orders/{id}/take", cma.take)
			r.Post("/orders/{id}/status", cma.changeStatus)
			r.Post("/location", cma.saveLocation)
		})

		// Раздел клиента: клиент — из токена, видит только свои заказы.
		r.Route("/client", func(r chi.Router) {
			r.Use(clientOnly)
			r.Get("/orders", cla.list)
			r.Post("/orders", cla.create)
			r.Get("/orders/{id}/history", cla.history)
			r.Get("/orders/{id}/tracking", cla.tracking)
			r.Post("/orders/{id}/status", cla.changeStatus)
		})

		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "Не найдено", nil)
		})
	})

	if deps.StaticDir != "" {
		r.NotFound(spaHandler(deps.StaticDir))
	}
	return r
}

// securityHeaders — базовые заголовки безопасности для всех ответов.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// noStore — ответы API не кэшируются ни браузером, ни прокси.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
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
