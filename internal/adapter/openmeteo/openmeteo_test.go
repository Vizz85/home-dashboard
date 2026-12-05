package openmeteo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestForecast(t *testing.T) {
	body, err := os.ReadFile("testdata/forecast.json")
	if err != nil {
		t.Fatal(err)
	}
	var query map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = map[string]string{}
		for k := range r.URL.Query() {
			query[k] = r.URL.Query().Get(k)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	berlin, _ := time.LoadLocation("Europe/Berlin")
	c := New(52.52, 13.405, berlin, srv.Client())
	c.BaseURL = srv.URL

	f, err := c.Forecast(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if query["latitude"] != "52.5200" || query["timezone"] != "Europe/Berlin" || query["forecast_days"] != "4" {
		t.Errorf("unexpected query %v", query)
	}
	if f.Current.TemperatureC != 3.7 || f.Current.Code != 61 || f.Current.Time.Hour() != 14 {
		t.Errorf("current = %+v", f.Current)
	}
	if len(f.Days) != 4 {
		t.Fatalf("days = %d", len(f.Days))
	}
	if d := f.Days[1]; d.MinC != -1.2 || d.MaxC != 4.0 || d.RainProbability != 20 || d.Date.Day() != 6 {
		t.Errorf("day 1 = %+v", d)
	}
	if f.Days[2].RainProbability != -1 {
		t.Errorf("null probability should be -1, got %d", f.Days[2].RainProbability)
	}
}

func TestForecastHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := New(0, 0, time.UTC, srv.Client())
	c.BaseURL = srv.URL
	if _, err := c.Forecast(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}
