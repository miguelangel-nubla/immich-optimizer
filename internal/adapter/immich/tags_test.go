package immich

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TagAsset says whether Immich changed the asset, which is the count in its
// answer, and GetAsset passes on updatedAt as Immich writes it: library mode
// waits for Immich after a change by these two.
func TestTagAssetSaysWhetherTheAssetChanged(t *testing.T) {
	answer := ""
	const updated = "2026-01-02T03:04:05.678Z"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/tags/assets":
			_, _ = w.Write([]byte(answer))
		case r.Method == http.MethodGet && r.URL.Path == "/api/assets/a":
			sum := base64.StdEncoding.EncodeToString(make([]byte, sha1.Size))
			_, _ = w.Write([]byte(`{"id":"a","checksum":"` + sum + `","updatedAt":"` + updated + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewLibraryClient(srv.URL, "key", srv.Client())
	ctx := context.Background()

	for _, tc := range []struct {
		answer string
		want   bool
	}{
		{`{"count":1}`, true},
		{`{"count":0}`, false},
		// No count: taken as changed, so that the caller waits for Immich.
		{`{}`, true},
	} {
		answer = tc.answer
		if got, err := c.TagAsset(ctx, "a", []string{"t"}); err != nil || got != tc.want {
			t.Errorf("answer %s: changed = %v, %v, want %v", tc.answer, got, err, tc.want)
		}
	}
	// Nothing to add is nothing asked.
	answer = "not JSON"
	if got, err := c.TagAsset(ctx, "a", nil); err != nil || got {
		t.Errorf("no tags: changed = %v, %v", got, err)
	}

	a, err := c.GetAsset(ctx, "a")
	if err != nil || a.UpdatedAt != updated {
		t.Errorf("updatedAt = %+v, %v, want %s", a, err, updated)
	}
}
