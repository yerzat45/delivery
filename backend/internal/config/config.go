// Package config читает настройки сервиса из переменных окружения.
package config

import "os"

type Config struct {
	HTTPAddr    string
	DatabaseURL string

	// Геокодер 2GIS.
	DGISKey         string // DGIS_API_KEY — ключ API 2GIS
	DGISGeocoderURL string // DGIS_GEOCODER_URL — адрес метода геокодирования (для тестов и прокси)
	GeocoderCity    string // GEOCODER_CITY — город, в котором ищутся адреса
}

func Load() Config {
	return Config{
		HTTPAddr:        getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:     getenv("DATABASE_URL", "postgres://tms:tms@localhost:5433/tms?sslmode=disable"),
		DGISKey:         os.Getenv("DGIS_API_KEY"),
		DGISGeocoderURL: os.Getenv("DGIS_GEOCODER_URL"),
		GeocoderCity:    os.Getenv("GEOCODER_CITY"),
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
