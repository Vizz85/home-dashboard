package screenpower

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/lists"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

type fakeDevice struct {
	cmds []string
	fail bool
}

func (d *fakeDevice) ScreenOn(context.Context) error  { return d.do("on") }
func (d *fakeDevice) ScreenOff(context.Context) error { return d.do("off") }
func (d *fakeDevice) Info(context.Context) (Info, error) {
	if d.fail {
		return Info{}, errors.New("tablet asleep")
	}
	b := 55
	return Info{Battery: &b}, nil
}
func (d *fakeDevice) do(c string) error {
	if d.fail {
		return errors.New("tablet asleep")
	}
	d.cmds = append(d.cmds, c)
	return nil
}

type movingClock struct{ t time.Time }

func (c *movingClock) Now() time.Time { return c.t }

type fakeLists struct{ l []lists.List }

func (f *fakeLists) Active() []lists.List { return f.l }

func hm(h, m int) time.Time { return time.Date(2026, 12, 9, h, m, 0, 0, berlin) }

func TestScheduleAndNewLists(t *testing.T) {
	dev := &fakeDevice{}
	clk := &movingClock{t: hm(5, 0)}
	ls := &fakeLists{}
	c := New([]Screen{{ID: "hallway", Device: dev, On: "06:15", Off: "22:30"}}, ls, clk, berlin)
	tick := func(h, m int) {
		t.Helper()
		clk.t = hm(h, m)
		if err := c.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	tick(5, 0)  // startup at night: off
	tick(5, 1)  // nothing changes
	tick(6, 15) // morning: on
	tick(6, 16) // nothing
	ls.l = []lists.List{{TemplateID: "before-school", Until: hm(7, 45)}}
	tick(7, 0) // a routine appears: on again
	tick(7, 1) // same routine: nothing
	ls.l = nil
	tick(22, 30) // night: off
	ls.l = []lists.List{{Key: "date@x", Until: hm(24, 0)}}
	tick(23, 0) // a list at night does not wake the screen
	if got := strings.Join(dev.cmds, ","); got != "off,on,on,off" {
		t.Errorf("commands = %s", got)
	}
	if st := c.States()[0]; st.LastCommand != "screenOff" || st.Awake {
		t.Errorf("state = %+v", st)
	}
	if err := c.RefreshInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := c.States()[0]; st.Info.Battery == nil || *st.Info.Battery != 55 || st.LastCommand != "screenOff" {
		t.Errorf("info = %+v", st)
	}
}

func TestFailureIsRetried(t *testing.T) {
	dev := &fakeDevice{fail: true}
	clk := &movingClock{t: hm(8, 0)}
	c := New([]Screen{{ID: "hallway", Device: dev, On: "06:00", Off: "22:00"}}, nil, clk, berlin)
	if err := c.Tick(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if st := c.States()[0]; st.LastError == "" {
		t.Errorf("state = %+v", st)
	}
	dev.fail = false
	clk.t = hm(8, 1)
	if err := c.Tick(context.Background()); err != nil || len(dev.cmds) != 1 || dev.cmds[0] != "on" {
		t.Errorf("retry: %v %v", err, dev.cmds)
	}
}

func TestWithinAcrossMidnight(t *testing.T) {
	for _, c := range []struct {
		h, m    int
		on, off string
		want    bool
	}{
		{23, 0, "22:00", "02:00", true},
		{1, 59, "22:00", "02:00", true},
		{2, 0, "22:00", "02:00", false},
		{12, 0, "06:00", "22:00", true},
		{12, 0, "bad", "22:00", true},
	} {
		if got := within(hm(c.h, c.m), c.on, c.off); got != c.want {
			t.Errorf("%02d:%02d in %s–%s = %v", c.h, c.m, c.on, c.off, got)
		}
	}
}
