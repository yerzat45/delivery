package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/yerzat45/delivery/backend/internal/geocode"
)

// MapConfig — настройки карты для frontend.
type MapConfig struct {
	MapGLKey string      // DGIS_MAPGL_KEY — ключ 2GIS MapGL; он попадает в браузер
	City     string      // GEOCODER_CITY
	Center   *[2]float64 // MAP_CENTER — [lon, lat]; если не задан, ищется центр города
}

type configAPI struct {
	cfg      MapConfig
	geocoder geocode.Geocoder

	mu     sync.Mutex
	center *[2]float64
}

func newConfigAPI(cfg MapConfig, g geocode.Geocoder) *configAPI {
	return &configAPI{cfg: cfg, geocoder: g, center: cfg.Center}
}

// get — GET /api/config: публичные настройки для frontend.
func (a *configAPI) get(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"mapgl_key":  a.cfg.MapGLKey,
		"city":       a.cfg.City,
		"map_center": a.mapCenter(r.Context()),
	})
}

// mapCenter возвращает центр карты: MAP_CENTER или координаты города из 2GIS.
// Удачный результат запоминается; при ошибке будет новая попытка на следующем запросе.
func (a *configAPI) mapCenter(ctx context.Context) *[2]float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.center != nil || a.cfg.City == "" || a.geocoder == nil {
		return a.center
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := a.geocoder.Geocode(ctx, a.cfg.City)
	if err != nil {
		return nil
	}
	a.center = &[2]float64{res[0].Lon, res[0].Lat}
	return a.center
}
