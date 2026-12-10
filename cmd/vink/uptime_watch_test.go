package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestWatchUptimeRedrawsAndSurvivesAFailedRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	calls := 0
	draw := func(w io.Writer) error {
		calls++
		switch calls {
		case 2:
			return errors.New("server away")
		case 4:
			cancel()
		}
		fmt.Fprintf(w, "view %d\n", calls)
		return nil
	}
	if err := watchUptime(ctx, &out, 5*time.Millisecond, draw); err != nil {
		t.Fatalf("an interrupted watch ends cleanly: %v", err)
	}
	got := out.String()
	// the failed refresh keeps the last view and says why; the next one recovers
	for _, want := range []string{"view 1\n\n", "view 1\n\ncould not refresh at ", ": server away\n", "view 3\n\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "view 2") || strings.Contains(got, "view 4") || strings.Contains(got, "\x1b[") {
		t.Fatalf("a failed or interrupted view is not shown, and a pipe gets no escape codes: %q", got)
	}

	// the first failure is the command's own
	first := errors.New("no such page")
	if err := watchUptime(context.Background(), &out, time.Millisecond, func(io.Writer) error { return first }); !errors.Is(err, first) {
		t.Fatalf("first failure: %v", err)
	}
}

func TestCLIUptimeWatch(t *testing.T) {
	e := newCLIEnv(t)
	e.monitor("web")
	if _, errs, code := e.run("", "uptime", "--watch", "--json"); code != 1 || !strings.Contains(errs, "leave out --json") {
		t.Fatalf("--watch --json: %d %s", code, errs)
	}
	if _, errs, code := e.run("", "uptime", "--watch", "--interval", "10ms"); code != 1 || !strings.Contains(errs, "at least 1s") {
		t.Fatalf("--interval 10ms: %d %s", code, errs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	var out, errb bytes.Buffer
	code := run(ctx, []string{"--color", "never", "uptime", "--watch", "--interval", "1s", "--width", "100"}, strings.NewReader(""), &out, &errb)
	if code != 0 || strings.Count(out.String(), "Prod  ·  ● All systems operational") != 2 {
		t.Fatalf("two views in a second and a half: %d %q %s", code, out.String(), errb.String())
	}
}
