package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/orders"
	"github.com/yerzat45/delivery/backend/internal/routing"
)

// liveTracking — где курьер и сколько ему осталось до адреса вручения.
type liveTracking struct {
	Lat         float64   `json:"lat"`
	Lon         float64   `json:"lon"`
	Accuracy    *float64  `json:"accuracy,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	DeliveryLat float64   `json:"delivery_lat"`
	DeliveryLon float64   `json:"delivery_lon"`
	routing.Estimate
}

type liveAPI struct {
	couriers  *couriers.Store
	estimator *routing.Estimator
}

// forOrder — курьер заказа на карте, если заказ в одном из statuses и от курьера есть свежая точка; иначе nil.
func (a *liveAPI) forOrder(ctx context.Context, o orders.Order, statuses ...string) *liveTracking {
	shown := false
	for _, s := range statuses {
		shown = shown || o.Status == s
	}
	if !shown || o.CourierID == nil || o.DeliveryLat == nil || o.DeliveryLon == nil {
		return nil
	}
	loc, err := a.couriers.LocationOf(ctx, *o.CourierID)
	if err != nil {
		if !errors.Is(err, couriers.ErrNotFound) {
			slog.Error("courier location", "err", err)
		}
		return nil
	}
	to := routing.Point{Lat: *o.DeliveryLat, Lon: *o.DeliveryLon}
	return &liveTracking{
		Lat: loc.Lat, Lon: loc.Lon, Accuracy: loc.Accuracy, UpdatedAt: loc.RecordedAt,
		DeliveryLat: to.Lat, DeliveryLon: to.Lon,
		Estimate: a.estimator.Estimate(ctx, routing.Point{Lat: loc.Lat, Lon: loc.Lon}, to),
	}
}

type locationRequest struct {
	Lat      *float64 `json:"lat"`
	Lon      *float64 `json:"lon"`
	Accuracy *float64 `json:"accuracy"`
}

// saveLocation — POST /api/courier/location {"lat", "lon", "accuracy"?}: геопозиция курьера.
// Хранится, только пока у курьера есть забранный заказ или заказ в пути: ответ {"tracking": false} —
// отправлять пока не нужно.
func (a *courierAppAPI) saveLocation(w http.ResponseWriter, r *http.Request) {
	c, ok := a.courier(w, r)
	if !ok {
		return
	}
	var req locationRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	valid := func(v *float64, limit float64) bool {
		return v != nil && !math.IsNaN(*v) && math.Abs(*v) <= limit
	}
	if !valid(req.Lat, 90) || !valid(req.Lon, 180) {
		writeError(w, http.StatusUnprocessableEntity, "Неверные координаты", nil)
		return
	}
	if req.Accuracy != nil && (math.IsNaN(*req.Accuracy) || *req.Accuracy < 0 || *req.Accuracy > 100000) {
		req.Accuracy = nil
	}
	stored, err := a.couriers.SaveLocation(r.Context(), c.ID, *req.Lat, *req.Lon, req.Accuracy)
	if err != nil {
		(&couriersAPI{}).storeFailed(w, "save courier location", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"tracking": stored})
}

// tracking — GET /api/client/orders/{id}/tracking: где курьер заказа клиента, пока заказ забран или в пути.
// {"courier": null}, если показать нечего.
func (a *clientAppAPI) tracking(w http.ResponseWriter, r *http.Request) {
	o, ok := a.own(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"courier": a.live.forOrder(r.Context(), o, orders.StatusPickedUp, orders.StatusInTransit),
	})
}

// courierLocations — GET /api/couriers/locations: свежие точки курьеров для карты диспетчера.
func (a *couriersAPI) locations(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Locations(r.Context())
	if err != nil {
		a.storeFailed(w, "courier locations", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}
