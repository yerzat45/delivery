package routing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStraight(t *testing.T) {
	// Алматы: проспект Абая, 52 → проспект Достык, 91 — около 2,5 км по прямой.
	d := Straight(Point{43.2383, 76.9456}, Point{43.2567, 76.9286})
	if d < 2400 || d > 2600 {
		t.Fatalf("straight distance: %d", d)
	}
	if Straight(Point{43.2, 76.9}, Point{43.2, 76.9}) != 0 {
		t.Fatal("same point must be 0")
	}
}

func TestClient(t *testing.T) {
	var got routeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"status":"FORBIDDEN"}`))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"status":"OK","result":[{"duration":501,"length":3305}]}`))
	}))
	defer srv.Close()

	m, s, err := NewClient(srv.URL, "secret").Route(context.Background(), Point{43.2383, 76.9456}, Point{43.2567, 76.9286})
	if err != nil || m != 3305 || s != 501 {
		t.Fatalf("route: %d %d %v", m, s, err)
	}
	if len(got.Points) != 2 || got.Points[0].Lat != 43.2383 || got.Points[1].Lon != 76.9286 || got.Transport != "driving" {
		t.Fatalf("request: %+v", got)
	}
	if _, _, err := NewClient(srv.URL, "wrong").Route(context.Background(), Point{}, Point{}); err == nil {
		t.Fatal("forbidden must fail")
	}
	// Ошибка сети не раскрывает адрес запроса с ключом.
	_, _, err = NewClient("http://127.0.0.1:1/route", "secret").Route(context.Background(), Point{}, Point{})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("network error: %v", err)
	}
}

type fakeRouter struct {
	calls int
	err   error
}

func (f *fakeRouter) Route(context.Context, Point, Point) (int, int, error) {
	f.calls++
	return 3305, 501, f.err
}

func TestEstimator(t *testing.T) {
	ctx := context.Background()
	a, b := Point{43.2383, 76.9456}, Point{43.2567, 76.9286}

	if est := (&Estimator{}).Estimate(ctx, a, b); est.ByRoad || est.Seconds != nil || est.Meters != Straight(a, b) {
		t.Fatalf("without router: %+v", est)
	}

	r := &fakeRouter{}
	e := &Estimator{Router: r}
	est := e.Estimate(ctx, a, b)
	if !est.ByRoad || est.Meters != 3305 || est.Seconds == nil || *est.Seconds != 501 {
		t.Fatalf("by road: %+v", est)
	}
	e.Estimate(ctx, a, b)
	if r.calls != 1 {
		t.Fatalf("same points must be cached: %d calls", r.calls)
	}
	e.Estimate(ctx, Point{43.24, 76.95}, b)
	if r.calls != 2 {
		t.Fatalf("new point must be routed: %d calls", r.calls)
	}

	// 2GIS недоступен — по прямой, и повтор не сразу.
	failing := &fakeRouter{err: errors.New("down")}
	e = &Estimator{Router: failing}
	if est := e.Estimate(ctx, a, b); est.ByRoad || est.Meters != Straight(a, b) {
		t.Fatalf("fallback: %+v", est)
	}
	e.Estimate(ctx, a, b)
	if failing.calls != 1 {
		t.Fatalf("failed route must not be retried at once: %d calls", failing.calls)
	}
}
