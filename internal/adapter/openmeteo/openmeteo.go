// Package openmeteo implements weather.Provider with the Open-Meteo
// forecast API (no API key needed for non-commercial use).
package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/weather"
)

// DefaultBaseURL is the public forecast endpoint.
const DefaultBaseURL = "https://api.open-meteo.com/v1/forecast"

// Client fetches forecasts for one location.
type Client struct {
	BaseURL   string
	Latitude  float64
	Longitude float64
	Location  *time.Location
	Days      int
	HTTP      *http.Client
}

// New returns a client for the given coordinates.
func New(lat, lon float64, loc *time.Location, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{BaseURL: DefaultBaseURL, Latitude: lat, Longitude: lon, Location: loc, Days: 4, HTTP: httpClient}
}

type response struct {
	Current struct {
		Time        string  `json:"time"`
		Temperature float64 `json:"temperature_2m"`
		WeatherCode int     `json:"weather_code"`
	} `json:"current"`
	Daily struct {
		Time        []string   `json:"time"`
		WeatherCode []int      `json:"weather_code"`
		Max         []float64  `json:"temperature_2m_max"`
		Min         []float64  `json:"temperature_2m_min"`
		RainProb    []*float64 `json:"precipitation_probability_max"`
	} `json:"daily"`
}

// Forecast implements weather.Provider.
func (c *Client) Forecast(ctx context.Context) (weather.Forecast, error) {
	q := url.Values{}
	q.Set("latitude", strconv.FormatFloat(c.Latitude, 'f', 4, 64))
	q.Set("longitude", strconv.FormatFloat(c.Longitude, 'f', 4, 64))
	q.Set("current", "temperature_2m,weather_code")
	q.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max")
	q.Set("timezone", c.Location.String())
	q.Set("forecast_days", strconv.Itoa(c.Days))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"?"+q.Encode(), nil)
	if err != nil {
		return weather.Forecast{}, err
	}
	req.Header.Set("User-Agent", "home-dashboard")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return weather.Forecast{}, fmt.Errorf("open-meteo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return weather.Forecast{}, fmt.Errorf("open-meteo: HTTP %d", resp.StatusCode)
	}
	var r response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return weather.Forecast{}, fmt.Errorf("open-meteo: decode: %w", err)
	}
	return c.convert(r)
}

func (c *Client) convert(r response) (weather.Forecast, error) {
	var f weather.Forecast
	t, err := time.ParseInLocation("2006-01-02T15:04", r.Current.Time, c.Location)
	if err != nil {
		return f, fmt.Errorf("open-meteo: current time %q: %w", r.Current.Time, err)
	}
	f.Current = weather.Current{Time: t, TemperatureC: r.Current.Temperature, Code: r.Current.WeatherCode}

	d := r.Daily
	n := len(d.Time)
	if len(d.WeatherCode) != n || len(d.Max) != n || len(d.Min) != n {
		return f, fmt.Errorf("open-meteo: daily arrays have different lengths")
	}
	for i := 0; i < n; i++ {
		date, err := time.ParseInLocation("2006-01-02", d.Time[i], c.Location)
		if err != nil {
			return f, fmt.Errorf("open-meteo: daily time %q: %w", d.Time[i], err)
		}
		rain := -1
		if i < len(d.RainProb) && d.RainProb[i] != nil {
			rain = int(math.Round(*d.RainProb[i]))
		}
		f.Days = append(f.Days, weather.Day{Date: date, Code: d.WeatherCode[i], MinC: d.Min[i], MaxC: d.Max[i], RainProbability: rain})
	}
	return f, nil
}
