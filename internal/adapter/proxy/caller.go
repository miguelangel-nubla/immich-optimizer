package proxy

import (
	"crypto/sha256"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/adapter/immich"
)

// callerTTL is how long credentials Immich accepted are not asked about
// again: a phone's backup sends many uploads in a row.
const callerTTL = time.Minute

// callerProbePath is what Immich is asked to find out whether it knows a
// caller: an asset that does not exist. Like the upload itself, the request
// may come from a user, an API key or a shared link, and Immich looks at
// the credentials before anything else: it answers 401 when it does not
// accept them, and something else (that there is no such asset, or that
// the key may not read assets) when it does. Nothing is read or changed.
const callerProbePath = "/api/assets/00000000-0000-0000-0000-000000000000"

// callerQuery are the query parameters Immich takes credentials from.
var callerQuery = []string{"key", "slug", "apiKey", "sessionKey"}

// callerCache remembers the credentials Immich accepted a moment ago. It is
// only a shortcut: Immich still decides about every upload itself.
type callerCache struct {
	mu    sync.Mutex
	until map[[sha256.Size]byte]time.Time
}

func (c *callerCache) known(key [sha256.Size]byte, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return now.Before(c.until[key])
}

func (c *callerCache) put(key [sha256.Size]byte, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until == nil || len(c.until) > 10000 {
		c.until = map[[sha256.Size]byte]time.Time{}
	}
	c.until[key] = now.Add(callerTTL)
}

// refuseUnknownCaller answers an upload whose credentials Immich does not
// accept, with Immich's own answer, and reports whether it did. Immich is
// asked before the upload is read: otherwise anyone who reaches the proxy
// could have files converted and kept in the undone folder without an
// account.
//
// Only Immich's 401 refuses. Whatever else happens (Immich cannot be
// reached, or fails) lets the upload through as before, and Immich decides
// when the file is sent to it.
func (s *Server) refuseUnknownCaller(w http.ResponseWriter, r *http.Request) bool {
	auth := immich.AuthHeaders(r.Header)
	query := url.Values{}
	for _, k := range callerQuery {
		if v := r.URL.Query().Get(k); v != "" {
			query.Set(k, v)
		}
	}
	h := sha256.New()
	_, _ = io.WriteString(h, query.Encode()+"\x00")
	for _, k := range []string{"Authorization", "X-Api-Key", "X-Immich-User-Token", "X-Immich-Session-Token", "X-Immich-Share-Key", "X-Immich-Share-Slug", "Cookie"} {
		_, _ = io.WriteString(h, strings.Join(auth.Values(k), ",")+"\x00")
	}
	var key [sha256.Size]byte
	h.Sum(key[:0])
	if s.callers.known(key, time.Now()) {
		return false
	}

	target := strings.TrimRight(s.cfg.UpstreamURL.String(), "/") + callerProbePath
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		return false
	}
	req.Header = immich.CallerHeaders(r.Header)
	resp, err := s.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		// An answer about the asset is an answer from past the door.
		if resp.StatusCode < http.StatusInternalServerError {
			s.callers.put(key, time.Now())
		}
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	s.logger.Printf("Upload from %s refused: Immich does not accept its credentials", r.RemoteAddr)
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write(body)
	return true
}
