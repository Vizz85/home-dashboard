package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestValidateExampleConfig(t *testing.T) {
	var out bytes.Buffer
	code := run([]string{"validate", "../../examples/config"}, &out, &out)
	if code != 0 {
		t.Fatalf("validate exited with %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "0 errors") {
		t.Errorf("unexpected output:\n%s", out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"frobnicate"}, &out, &out); code != 2 {
		t.Fatalf("exit code = %d", code)
	}
}
