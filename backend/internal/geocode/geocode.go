// Package geocode находит координаты адреса через Геокодер 2GIS (Catalog API 3.0).
package geocode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultURL — адрес метода геокодирования 2GIS.
const DefaultURL = "https://catalog.api.2gis.com/3.0/items/geocode"

var (
	// ErrNotConfigured — не задан ключ 2GIS.
	ErrNotConfigured = errors.New("geocoder is not configured")
	// ErrNotFound — геокодер не нашёл адрес.
	ErrNotFound = errors.New("address not found")
)

// Result — найденный адрес с координатами.
type Result struct {
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

// Geocoder ищет адрес и возвращает подходящие варианты, лучший — первым.
type Geocoder interface {
	Geocode(ctx context.Context, query string) ([]Result, error)
}

// Client — клиент Геокодера 2GIS.
type Client struct {
	URL  string
	Key  string
	City string // если задан, добавляется в начало запроса, чтобы искать в одном городе
	HTTP *http.Client
}

func NewClient(baseURL, key, city string) *Client {
	if baseURL == "" {
		baseURL = DefaultURL
	}
	return &Client{
		URL:  baseURL,
		Key:  key,
		City: city,
		HTTP: &http.Client{Timeout: 5 * time.Second},
	}
}

type apiResponse struct {
	Meta struct {
		Code  int `json:"code"`
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"meta"`
	Result struct {
		Items []struct {
			FullName    string `json:"full_name"`
			AddressName string `json:"address_name"`
			Name        string `json:"name"`
			Point       *struct {
				Lat float64 `json:"lat"`
				Lon float64 `json:"lon"`
			} `json:"point"`
		} `json:"items"`
	} `json:"result"`
}

func (c *Client) Geocode(ctx context.Context, query string) ([]Result, error) {
	if c.Key == "" {
		return nil, ErrNotConfigured
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, ErrNotFound
	}
	if c.City != "" && !strings.Contains(strings.ToLower(query), strings.ToLower(c.City)) {
		query = c.City + ", " + query
	}

	params := url.Values{}
	params.Set("q", query)
	params.Set("fields", "items.point")
	params.Set("key", c.Key)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("2gis geocoder: %w", err)
	}
	defer resp.Body.Close()

	var body apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("2gis geocoder: HTTP %d, decode response: %w", resp.StatusCode, err)
	}

	code := body.Meta.Code
	if code == 0 {
		code = resp.StatusCode
	}
	switch {
	case code == http.StatusNotFound:
		return nil, ErrNotFound
	case code != http.StatusOK:
		msg := ""
		if body.Meta.Error != nil {
			msg = body.Meta.Error.Type + ": " + body.Meta.Error.Message
		}
		return nil, fmt.Errorf("2gis geocoder: code %d %s", code, msg)
	}

	var out []Result
	for _, it := range body.Result.Items {
		if it.Point == nil {
			continue
		}
		addr := it.FullName
		if addr == "" {
			addr = it.AddressName
		}
		if addr == "" {
			addr = it.Name
		}
		out = append(out, Result{Address: addr, Lat: it.Point.Lat, Lon: it.Point.Lon})
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}
