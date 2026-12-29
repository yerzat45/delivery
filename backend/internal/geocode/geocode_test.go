package geocode

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientGeocode(t *testing.T) {
	var gotQuery, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		gotKey = r.URL.Query().Get("key")
		switch gotQuery {
		case "Астана, нет такого":
			_, _ = w.Write([]byte(`{"meta":{"code":404,"error":{"type":"itemNotFound","message":"Results not found"}}}`))
		case "Астана, плохой ключ":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"meta":{"code":403,"error":{"type":"keyIsBlocked","message":"Key is blocked"}}}`))
		default:
			_, _ = w.Write([]byte(`{"meta":{"code":200},"result":{"total":2,"items":[
				{"full_name":"Астана, проспект Мангилик Ел, 55","point":{"lat":51.09,"lon":71.41}},
				{"name":"без координат"}
			]}}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "test-key", "Астана")
	ctx := context.Background()

	res, err := c.Geocode(ctx, "проспект Мангилик Ел, 55")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotQuery != "Астана, проспект Мангилик Ел, 55" || gotKey != "test-key" {
		t.Fatalf("query sent: q=%q key=%q", gotQuery, gotKey)
	}
	if len(res) != 1 || res[0].Address != "Астана, проспект Мангилик Ел, 55" || res[0].Lat != 51.09 || res[0].Lon != 71.41 {
		t.Fatalf("unexpected result: %+v", res)
	}

	if _, err := c.Geocode(ctx, "астана, проспект Мангилик Ел, 55"); err != nil || gotQuery != "астана, проспект Мангилик Ел, 55" {
		t.Fatalf("city must not be added twice: q=%q err=%v", gotQuery, err)
	}

	if _, err := c.Geocode(ctx, "нет такого"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}

	if _, err := c.Geocode(ctx, "плохой ключ"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("want upstream error, got %v", err)
	}

	if _, err := NewClient(srv.URL, "", "").Geocode(ctx, "x"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}
