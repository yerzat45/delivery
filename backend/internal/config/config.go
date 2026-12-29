// Package config читает настройки сервиса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	HTTPAddr    string
	DatabaseURL string

	// Геокодер 2GIS.
	DGISKey         string // DGIS_API_KEY — ключ API 2GIS
	DGISGeocoderURL string // DGIS_GEOCODER_URL — адрес метода геокодирования (для тестов и прокси)
	GeocoderCity    string // GEOCODER_CITY — город, в котором ищутся адреса

	// Карта 2GIS MapGL.
	DGISMapGLKey string      // DGIS_MAPGL_KEY — ключ MapGL (передаётся в браузер)
	MapCenter    *[2]float64 // MAP_CENTER — "долгота,широта" центра карты

	// PUBLIC_URL — адрес сервиса для ссылок в уведомлениях, например https://tms.example.com.
	PublicURL string

	// WhatsApp через ChatApp (https://api.chatapp.online/docs/).
	ChatAppEmail     string // CHATAPP_EMAIL
	ChatAppPassword  string // CHATAPP_PASSWORD
	ChatAppAppID     string // CHATAPP_APP_ID
	ChatAppLicenseID string // CHATAPP_LICENSE_ID
	ChatAppMessenger string // CHATAPP_MESSENGER — grWhatsApp (по умолчанию), caWhatsApp или WhatsApp
	ChatAppURL       string // CHATAPP_URL — адрес API (для тестов и прокси)
}

func Load() (Config, error) {
	center, err := parseCenter(os.Getenv("MAP_CENTER"))
	if err != nil {
		return Config{}, err
	}
	return Config{
		HTTPAddr:        getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:     getenv("DATABASE_URL", "postgres://tms:tms@localhost:5433/tms?sslmode=disable"),
		DGISKey:         os.Getenv("DGIS_API_KEY"),
		DGISGeocoderURL: os.Getenv("DGIS_GEOCODER_URL"),
		GeocoderCity:    os.Getenv("GEOCODER_CITY"),
		DGISMapGLKey:    os.Getenv("DGIS_MAPGL_KEY"),
		MapCenter:       center,

		PublicURL:        os.Getenv("PUBLIC_URL"),
		ChatAppEmail:     os.Getenv("CHATAPP_EMAIL"),
		ChatAppPassword:  os.Getenv("CHATAPP_PASSWORD"),
		ChatAppAppID:     os.Getenv("CHATAPP_APP_ID"),
		ChatAppLicenseID: os.Getenv("CHATAPP_LICENSE_ID"),
		ChatAppMessenger: getenv("CHATAPP_MESSENGER", "grWhatsApp"),
		ChatAppURL:       getenv("CHATAPP_URL", "https://api.chatapp.online"),
	}, nil
}

func parseCenter(s string) (*[2]float64, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) == 2 {
		lon, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil && lon >= -180 && lon <= 180 && lat >= -90 && lat <= 90 {
			return &[2]float64{lon, lat}, nil
		}
	}
	return nil, fmt.Errorf("MAP_CENTER: want \"lon,lat\", got %q", s)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
