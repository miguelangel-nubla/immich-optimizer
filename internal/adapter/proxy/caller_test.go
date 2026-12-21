package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An upload with credentials Immich does not accept is answered as Immich
// would, before anything is converted or kept.
func TestUploadWithUnknownCredentialsIsRefusedBeforeConverting(t *testing.T) {
	up := newUpstream(t)
	conv := optimizedTo(t, "small")
	server := newTestServer(t, up.srv.URL, conv)

	for _, c := range []struct{ key, query string }{{"wrong", ""}, {"", "key=wrong"}} {
		req := uploadReq(t, "a.jpg", "content")
		req.URL.RawQuery = c.query
		if c.key != "" {
			req.Header.Set("x-api-key", c.key)
		}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Invalid API key") {
			t.Fatalf("%+v: got %d %s", c, rec.Code, rec.Body.String())
		}
	}
	if conv.calls.Load() != 0 || up.count() != 0 {
		t.Errorf("converted %d, uploaded %d", conv.calls.Load(), up.count())
	}

	// Accepted credentials are asked about once, not for every upload. A
	// shared link's key is in the query, and goes along; the rest of the
	// query does not.
	for i, query := range []string{"", "", "key=link&visibility=timeline"} {
		req := uploadReq(t, "a.jpg", "content "+string(rune('a'+i)))
		req.URL.RawQuery = query
		req.Header.Set("x-api-key", "good")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%q: got %d %s", query, rec.Code, rec.Body.String())
		}
	}
	up.mu.Lock()
	defer up.mu.Unlock()
	want := "wrong? ?key=wrong good? good?key=link"
	if got := strings.Join(up.asked, " "); got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
}

// An Immich that cannot say (it is down, or fails) does not refuse anyone:
// the upload is handled as before, and Immich decides when it is sent on.
func TestUploadIsNotRefusedWhenImmichCannotSay(t *testing.T) {
	var uploads int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		uploads++
		w.WriteHeader(http.StatusCreated)
	}))
	defer upstream.Close()
	server := newTestServer(t, upstream.URL, optimizedTo(t, "small"))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, uploadReq(t, "a.jpg", "content"))
	if rec.Code != http.StatusCreated || uploads != 1 {
		t.Fatalf("got %d, %d upload(s)", rec.Code, uploads)
	}
}
