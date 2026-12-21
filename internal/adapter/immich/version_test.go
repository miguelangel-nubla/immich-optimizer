package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestServerVersion(t *testing.T) {
	answer, status := v32, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/server/version" || r.Header.Get("x-api-key") != "" {
			t.Errorf("asked %s with key %q", r.URL.Path, r.Header.Get("x-api-key"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	// A trailing slash in the address is the same address.
	v, err := ServerVersion(context.Background(), srv.URL+"/", srv.Client())
	if err != nil || v != (Version{3, 2, 0}) || v.String() != "3.2.0" {
		t.Fatalf("%v, %v", v, err)
	}
	// Not Immich, or not ready: an error, never a version.
	for _, c := range []struct {
		status int
		answer string
	}{{http.StatusBadGateway, ""}, {http.StatusOK, "<html>hello</html>"}, {http.StatusOK, "{}"}, {http.StatusNotFound, v32}} {
		status, answer = c.status, c.answer
		if v, err := ServerVersion(context.Background(), srv.URL, srv.Client()); err == nil {
			t.Errorf("status %d, answer %q: version %v without an error", c.status, c.answer, v)
		}
	}
}

func TestVersionCheck(t *testing.T) {
	newer := Version{TestedVersion.Major, TestedVersion.Minor + 1, 0}
	for _, c := range []struct {
		v             Version
		library       bool
		refused, warn bool
	}{
		{Version{2, 9, 9}, false, true, false},
		{Version{3, 0, 0}, false, false, false},
		{Version{3, 1, 5}, false, false, false},
		// Library mode needs more than the other modes.
		{Version{3, 1, 5}, true, true, false},
		{Version{3, 2, 0}, true, false, false},
		{TestedVersion, true, false, false},
		// A later patch of the tested series is that series.
		{Version{TestedVersion.Major, TestedVersion.Minor, TestedVersion.Patch + 7}, true, false, false},
		{newer, false, false, true},
		{Version{TestedVersion.Major + 1, 0, 0}, true, false, true},
	} {
		warning, err := c.v.Check(c.library)
		if (err != nil) != c.refused || (warning != "") != c.warn {
			t.Errorf("%s (library %v): warning %q, err %v", c.v, c.library, warning, err)
		}
		if err != nil && !strings.Contains(err.Error(), c.v.String()) {
			t.Errorf("the error does not name the version: %v", err)
		}
	}
}

// TestedVersion is the Immich the API contract describes, which is the one
// the end-to-end tests run: moving the contract to another Immich moves it.
func TestTestedVersionIsTheContractsVersion(t *testing.T) {
	if os.Getenv("IO_IMMICH_SPEC") != "" {
		t.Skip("the contract is being rebuilt for another Immich")
	}
	data, err := os.ReadFile(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("v%s", TestedVersion); c.Version != want {
		t.Errorf("the API contract is for Immich %s, TestedVersion says %s: set TestedVersion in version.go", c.Version, want)
	}
	compose, err := os.ReadFile("../../../e2e/docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(compose), "${IMMICH_VERSION:-v"+TestedVersion.String()+"}") {
		t.Errorf("e2e/docker-compose.yml does not run Immich v%s by default", TestedVersion)
	}
}
