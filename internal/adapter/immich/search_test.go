package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// searchServer answers /server/version with version and /search/metadata
// with pages, one per request.
func searchServer(t *testing.T, version string, pages ...string) *LibraryClient {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/server/version":
			_, _ = w.Write([]byte(version))
		case "/api/search/metadata":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if n > 0 && body["cursor"] != "c1" {
				t.Errorf("page %d asked with cursor %v", n+1, body["cursor"])
			}
			_, _ = w.Write([]byte(pages[n]))
			n++
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return NewLibraryClient(srv.URL, "key", srv.Client())
}

const v32 = `{"major":3,"minor":2,"patch":0,"prerelease":null}`

func TestSearchFollowsTheCursor(t *testing.T) {
	c := searchServer(t, v32,
		`{"assets":{"items":[{"id":"a"}],"nextCursor":"c1"}}`,
		`{"assets":{"items":[{"id":"b"}],"nextCursor":null}}`)
	ids, err := c.TaggedAssetIDs(context.Background(), "tag")
	if err != nil || strings.Join(ids, ",") != "a,b" {
		t.Fatalf("%v, %v", ids, err)
	}
}

// Immich before 3.2 drops the filter and the cursor without an error.
func TestSearchRefusesAnImmichOlderThan32(t *testing.T) {
	c := searchServer(t, `{"major":3,"minor":1,"patch":4}`)
	if _, err := c.TaggedAssetIDs(context.Background(), "tag"); err == nil || !strings.Contains(err.Error(), "3.2 or later") {
		t.Fatalf("err = %v", err)
	}
}

// A reply without nextCursor is not taken as the whole answer.
func TestSearchRefusesAReplyWithoutNextCursor(t *testing.T) {
	c := searchServer(t, v32, `{"assets":{"items":[{"id":"a"}],"nextPage":"2"}}`)
	if _, err := c.TaggedAssetIDs(context.Background(), "tag"); err == nil || !strings.Contains(err.Error(), "nextCursor") {
		t.Fatalf("err = %v", err)
	}
}
