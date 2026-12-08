package fully

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCurrentAPI(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("password") != "s3cret" {
			_, _ = w.Write([]byte(`{"status":"Error","statustext":"Please login"}`))
			return
		}
		got = append(got, r.URL.Path)
		switch r.URL.Path {
		case "/getDeviceInfo":
			_, _ = w.Write([]byte(`{"batteryLevel":57,"plugged":true,"isScreenOn":false}`))
		default:
			_, _ = w.Write([]byte(`{"status":"OK","statustext":"Switching the screen on"}`))
		}
	}))
	defer srv.Close()
	c := New(strings.TrimPrefix(srv.URL, "http://"), "s3cret", nil)
	ctx := context.Background()

	if err := c.ScreenOn(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.ScreenOff(ctx); err != nil {
		t.Fatal(err)
	}
	in, err := c.DeviceInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if *in.Battery != 57 || !*in.Plugged || *in.ScreenOn {
		t.Errorf("info = %d %v %v", *in.Battery, *in.Plugged, *in.ScreenOn)
	}
	if strings.Join(got, ",") != "/screenOn,/screenOff,/getDeviceInfo" {
		t.Errorf("paths = %v", got)
	}

	bad := New(strings.TrimPrefix(srv.URL, "http://"), "wrong", nil)
	if err := bad.ScreenOn(ctx); err == nil || !strings.Contains(err.Error(), "Please login") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("wrong password: %v", err)
	}
}

func TestLegacyAPI(t *testing.T) {
	var cmds []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		cmds = append(cmds, r.URL.Query().Get("cmd"))
		_, _ = w.Write([]byte(`{"batteryLevel":"80","isPlugged":"false","screenOn":true}`))
	}))
	defer srv.Close()
	c := New(strings.TrimPrefix(srv.URL, "http://"), "pw", nil)
	if err := c.ScreenOn(context.Background()); err != nil {
		t.Fatal(err)
	}
	in, err := c.DeviceInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *in.Battery != 80 || *in.Plugged || !*in.ScreenOn {
		t.Errorf("info = %+v", in)
	}
	if strings.Join(cmds, ",") != "screenOn,deviceInfo" {
		t.Errorf("cmds = %v", cmds)
	}
}

func TestErrorsHideThePassword(t *testing.T) {
	c := New("127.0.0.1:1", "topsecret", nil)
	err := c.ScreenOn(context.Background())
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("err = %v", err)
	}
}
