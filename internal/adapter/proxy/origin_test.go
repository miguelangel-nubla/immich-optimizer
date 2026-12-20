package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	customlogger "github.com/miguelangel-nubla/immich-optimizer/internal/logger"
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

// Immich checks the origin of a websocket handshake too, and the proxy
// carries the app's websocket itself, apart from every other request.
func TestProxyMarksSameOriginOnTheWebsocket(t *testing.T) {
	var site, extensions []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site = r.Header.Values("Sec-Fetch-Site")
		extensions = r.Header.Values("Sec-WebSocket-Extensions")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	s := NewServer(Config{UpstreamURL: u}, &fakeConverter{}, customlogger.NewWithLevel(nil, "error", ""))
	srv := httptest.NewServer(s)
	defer srv.Close()
	defer s.Cancel()

	for _, c := range []struct{ name, origin, want string }{
		{"same origin", "http://photos.lan:2283", "same-origin"},
		{"other host", "http://evil.example", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			site, extensions = nil, []string{"not asked"}
			req, err := http.NewRequest(http.MethodGet, srv.URL+socketPath+"?EIO=4&transport=websocket", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = "photos.lan:2283"
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			req.Header.Set("Sec-WebSocket-Extensions", "permessage-deflate")
			req.Header.Set("Origin", c.origin)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("expected Immich's 403, got %d", resp.StatusCode)
			}
			// The extensions are taken out only where the proxy carries the
			// websocket itself: this request went that way.
			if len(extensions) != 0 {
				t.Fatalf("the handshake did not go through the proxy's own websocket path: Sec-WebSocket-Extensions %q", extensions)
			}
			if got := strings.Join(site, ","); got != c.want {
				t.Fatalf("Sec-Fetch-Site at Immich: %q, want %q", got, c.want)
			}
		})
	}
}
