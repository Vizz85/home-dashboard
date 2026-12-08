// Package fully talks to Fully Kiosk Browser's REST interface (Remote
// Administration, a PLUS feature) on a wall tablet: switch the screen on and
// off and read battery and screen state.
//
// Endpoints follow the current documentation (/screenOn, /getDeviceInfo);
// older app versions only know the query form (?cmd=screenOn), which is
// tried when the first form answers 404.
package fully

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is one tablet.
type Client struct {
	base     string // http://host:2323
	password string
	http     *http.Client
}

// New returns a client for host ("192.168.178.60" or "tablet:2323"; port
// 2323 is the default).
func New(host, password string, hc *http.Client) *Client {
	if !strings.Contains(host, ":") {
		host += ":2323"
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: "http://" + host, password: password, http: hc}
}

// Info is what the status page shows about a tablet. Fields the app does
// not report stay nil.
type Info struct {
	Battery  *int
	Plugged  *bool
	ScreenOn *bool
}

// ScreenOn wakes the screen.
func (c *Client) ScreenOn(ctx context.Context) error { return c.command(ctx, "screenOn", nil) }

// ScreenOff turns the screen off (the app keeps running).
func (c *Client) ScreenOff(ctx context.Context) error { return c.command(ctx, "screenOff", nil) }

// DeviceInfo reads battery and screen state.
func (c *Client) DeviceInfo(ctx context.Context) (Info, error) {
	var raw map[string]any
	if err := c.command(ctx, "getDeviceInfo", &raw); err != nil {
		return Info{}, err
	}
	var in Info
	if v, ok := number(raw, "batteryLevel"); ok {
		in.Battery = &v
	}
	if v, ok := boolean(raw, "plugged", "isPlugged"); ok {
		in.Plugged = &v
	}
	if v, ok := boolean(raw, "isScreenOn", "screenOn"); ok {
		in.ScreenOn = &v
	}
	return in, nil
}

// command calls one endpoint. Errors never contain the password.
func (c *Client) command(ctx context.Context, cmd string, out any) error {
	q := url.Values{"type": {"json"}, "password": {c.password}}
	status, body, err := c.get(ctx, "/"+cmd, q)
	if err == nil && status == http.StatusNotFound {
		legacy := map[string]string{"getDeviceInfo": "deviceInfo"}[cmd]
		if legacy == "" {
			legacy = cmd
		}
		q.Set("cmd", legacy)
		status, body, err = c.get(ctx, "/", q)
	}
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("fully %s: HTTP %d", cmd, status)
	}
	var reply map[string]any
	if json.Unmarshal(body, &reply) == nil {
		if s, _ := reply["status"].(string); strings.EqualFold(s, "error") {
			msg, _ := reply["statustext"].(string)
			return fmt.Errorf("fully %s: %s", cmd, msg)
		}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("fully %s: %w", cmd, err)
		}
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error contains the URL with the password: report the host only.
		var ue *url.Error
		if errors.As(err, &ue) {
			return 0, nil, fmt.Errorf("fully %s: %w", strings.TrimPrefix(c.base, "http://"), ue.Err)
		}
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func number(m map[string]any, key string) (int, bool) {
	switch v := m[key].(type) {
	case float64:
		return int(v), true
	case string:
		var n int
		_, err := fmt.Sscan(v, &n)
		return n, err == nil
	}
	return 0, false
}

func boolean(m map[string]any, keys ...string) (bool, bool) {
	for _, k := range keys {
		switch v := m[k].(type) {
		case bool:
			return v, true
		case string:
			return v == "true" || v == "1", true
		}
	}
	return false, false
}
