package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/adapter/immich"
	customlogger "github.com/miguelangel-nubla/immich-optimizer/internal/logger"
)

// The start waits for an Immich that is not up yet, and a signal ends the
// wait.
func TestWaitForImmich(t *testing.T) {
	prev := immichRetryEvery
	immichRetryEvery = 5 * time.Millisecond
	defer func() { immichRetryEvery = prev }()
	log := customlogger.NewWithLevel(nil, "error", "")

	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway) // still starting
			return
		}
		_, _ = w.Write([]byte(`{"major":3,"minor":4,"patch":2}`))
	}))
	defer srv.Close()
	v, ok := waitForImmich(log, srv.URL, srv.Client(), make(chan os.Signal))
	if !ok || v != (immich.Version{Major: 3, Minor: 4, Patch: 2}) || asked.Load() != 3 {
		t.Fatalf("version %v, answered %v, asked %d times", v, ok, asked.Load())
	}

	down := httptest.NewServer(http.NotFoundHandler())
	down.Close() // nothing listens there any more
	stop := make(chan os.Signal, 1)
	stop <- syscall.SIGTERM
	if _, ok := waitForImmich(log, down.URL, http.DefaultClient, stop); ok {
		t.Fatal("an Immich that does not answer was taken as answering")
	}
}

// While it runs the optimizer asks again: a newer Immich is said, an older
// one than it works with ends it, and an Immich that is down is neither.
func TestWatchImmichVersion(t *testing.T) {
	prev := immichCheckEvery
	immichCheckEvery = 5 * time.Millisecond
	defer func() { immichCheckEvery = prev }()

	// The version the optimizer started with, and one of a newer series than
	// it was tested with.
	start := immich.TestedVersion
	newer := immich.Version{Major: start.Major + 1}
	answer := func(v immich.Version) string {
		return fmt.Sprintf(`{"major":%d,"minor":%d,"patch":%d}`, v.Major, v.Minor, v.Patch)
	}
	answers := []string{
		answer(start), // as at the start
		"",            // restarting
		answer(newer),
		answer(newer),
		`{"major":3,"minor":1,"patch":0}`,
	}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		a := answers[min(int(asked.Add(1))-1, len(answers)-1)]
		if a == "" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(a))
	}))
	defer srv.Close()

	var out bytes.Buffer
	logger := customlogger.NewWithLevel(log.New(&out, "", 0), "info", "")
	err := watchImmichVersion(context.Background(), logger, srv.URL, srv.Client(), true, start)
	if err == nil || !strings.Contains(err.Error(), "3.1.0 is too old") || !strings.Contains(err.Error(), "it was "+newer.String()) {
		t.Fatalf("err = %v, want Immich 3.1.0 refused after %s", err, newer)
	}
	if n := strings.Count(out.String(), fmt.Sprintf("Immich is now version %s (it was %s)", newer, start)); n != 1 {
		t.Errorf("the new version was said %d times, want once:\n%s", n, out.String())
	}
	if n := strings.Count(out.String(), "newer than"); n != 1 {
		t.Errorf("the warning about a newer Immich was given %d times, want once:\n%s", n, out.String())
	}

	// Nothing changes: it runs until it is stopped, and says nothing.
	same := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(answer(start)))
	}))
	defer same.Close()
	out.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if err := watchImmichVersion(ctx, logger, same.URL, same.Client(), true, start); err != nil || out.Len() != 0 {
		t.Errorf("err = %v, log = %q, want neither", err, out.String())
	}
}
