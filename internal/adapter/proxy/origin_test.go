package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The request reaches Immich with its own Host, so the proxy has to tell it
// that a request came from the same origin, on every way it forwards one.
func TestProxyMarksSameOrigin(t *testing.T) {
	var got []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values("Sec-Fetch-Site")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"asset-1"}`))
	}))
	defer upstream.Close()

	requests := map[string]func() *http.Request{
		"passed on": func() *http.Request {
			return httptest.NewRequest(http.MethodPost, "/api/search/metadata", strings.NewReader("{}"))
		},
		"upload": func() *http.Request { return uploadReq(t, "a.jpg", "original") },
		"sync stream": func() *http.Request {
			return httptest.NewRequest(http.MethodPost, syncStreamPath, strings.NewReader("{}"))
		},
	}
	cases := []struct {
		name, origin, site, want string
	}{
		{"same origin", "http://photos.lan:2283", "", "same-origin"},
		{"other host", "http://evil.example", "", ""},
		{"other port", "http://photos.lan:8080", "", ""},
		{"no origin", "", "", ""},
		{"opaque origin", "null", "", ""},
		{"browser says cross-site", "http://photos.lan:2283", "cross-site", "cross-site"},
	}
	for kind, newReq := range requests {
		for _, c := range cases {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				got = nil
				req := newReq()
				req.Host = "photos.lan:2283"
				if c.origin != "" {
					req.Header.Set("Origin", c.origin)
				}
				if c.site != "" {
					req.Header.Set("Sec-Fetch-Site", c.site)
				}
				server := newTestServer(t, upstream.URL, optimizedTo(t, "converted"))
				rec := httptest.NewRecorder()
				server.ServeHTTP(rec, req)
				if rec.Code != http.StatusCreated {
					t.Fatalf("expected 201, got %d %s", rec.Code, rec.Body.String())
				}
				if s := strings.Join(got, ","); s != c.want {
					t.Fatalf("Sec-Fetch-Site at Immich: %q, want %q", s, c.want)
				}
			})
		}
	}
}
