// Package routing считает, сколько курьеру осталось до адреса: по дороге через Routing API 2GIS,
// а если он недоступен — по прямой.
package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// DefaultURL — метод построения маршрута 2GIS (Routing API 7.0.0).
const DefaultURL = "https://routing.api.2gis.com/routing/7.0.0/global"

// Point — координаты в градусах.
type Point struct {
	Lat float64
	Lon float64
}

// Estimate — сколько осталось до точки.
type Estimate struct {
	Meters int `json:"distance_m"`
	// Seconds — время в пути по дороге; nil, если расстояние посчитано по прямой.
	Seconds *int `json:"duration_s,omitempty"`
	// ByRoad — расстояние по дорогам (2GIS); false — по прямой.
	ByRoad bool `json:"by_road"`
}

// Router строит маршрут между двумя точками.
type Router interface {
	Route(ctx context.Context, from, to Point) (meters, seconds int, err error)
}

// Straight — расстояние по прямой между точками (формула гаверсинусов), в метрах.
func Straight(a, b Point) int {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (b.Lat - a.Lat) * rad
	dLon := (b.Lon - a.Lon) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return int(math.Round(2 * r * math.Asin(math.Min(1, math.Sqrt(h)))))
}

// Client — клиент Routing API 2GIS (маршрут для автомобиля).
type Client struct {
	URL  string
	Key  string
	HTTP *http.Client
}

func NewClient(url, key string) *Client {
	if url == "" {
		url = DefaultURL
	}
	return &Client{URL: url, Key: key, HTTP: &http.Client{Timeout: 4 * time.Second}}
}

type routeRequest struct {
	Points    []routePoint `json:"points"`
	Transport string       `json:"transport"`
	Output    string       `json:"output"`
}

type routePoint struct {
	Type string  `json:"type"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type routeResponse struct {
	Status string `json:"status"`
	Result []struct {
		Duration int `json:"duration"`
		Length   int `json:"length"`
	} `json:"result"`
}

func (c *Client) Route(ctx context.Context, from, to Point) (int, int, error) {
	if c.Key == "" {
		return 0, 0, errors.New("routing: no key")
	}
	body, _ := json.Marshal(routeRequest{
		Points:    []routePoint{{"stop", from.Lat, from.Lon}, {"stop", to.Lat, to.Lon}},
		Transport: "driving",
		Output:    "summary",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"?key="+c.Key, bytes.NewReader(body))
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // без адреса: в нём ключ
		}
		return 0, 0, fmt.Errorf("routing: %w", err)
	}
	defer resp.Body.Close()
	var r routeResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return 0, 0, fmt.Errorf("routing: HTTP %d: %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || r.Status != "OK" || len(r.Result) == 0 {
		return 0, 0, fmt.Errorf("routing: HTTP %d, status %q", resp.StatusCode, r.Status)
	}
	return r.Result[0].Length, r.Result[0].Duration, nil
}

// Estimator считает оставшееся расстояние и запоминает ответы: маршрут строится заново, только когда
// курьер прислал новую точку, поэтому частые запросы страницы отслеживания не расходуют лимит 2GIS.
type Estimator struct {
	Router Router // nil — только по прямой

	mu    sync.Mutex
	cache map[cacheKey]cached
}

type cacheKey struct {
	from, to Point
}

type cached struct {
	est Estimate
	at  time.Time
}

// cacheTTL — сколько помнить маршрут; неудачная попытка повторяется не чаще раза в минуту.
const cacheTTL = 10 * time.Minute

// Estimate — сколько осталось от from до to.
func (e *Estimator) Estimate(ctx context.Context, from, to Point) Estimate {
	straight := Estimate{Meters: Straight(from, to)}
	if e == nil || e.Router == nil {
		return straight
	}
	key := cacheKey{from, to}
	now := time.Now()
	e.mu.Lock()
	if c, ok := e.cache[key]; ok && now.Sub(c.at) < cacheTTL && (c.est.ByRoad || now.Sub(c.at) < time.Minute) {
		e.mu.Unlock()
		return c.est
	}
	e.mu.Unlock()

	est := straight
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if m, s, err := e.Router.Route(ctx, from, to); err == nil {
		est = Estimate{Meters: m, Seconds: &s, ByRoad: true}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cache == nil || len(e.cache) > 1000 {
		e.cache = make(map[cacheKey]cached)
	}
	e.cache[key] = cached{est, now}
	return est
}
