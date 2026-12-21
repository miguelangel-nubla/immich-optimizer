package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Version is the version of an Immich server.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// series compares the release series (major.minor) of two versions: below
// zero when v's is older than o's, above when it is newer.
func (v Version) series(o Version) int {
	if v.Major != o.Major {
		return v.Major - o.Major
	}
	return v.Minor - o.Minor
}

var (
	// MinVersion is the oldest Immich the optimizer works with. Uploads do
	// not send what Immich 1.x and 2.x required of them.
	MinVersion = Version{Major: 3}
	// MinLibraryVersion is the oldest Immich whose asset search library
	// mode can use: the filter and the cursor of /search/metadata came in
	// 3.2. An older Immich drops both without an error and answers with the
	// first page of the whole library, which would look like a complete
	// answer.
	MinLibraryVersion = Version{Major: 3, Minor: 2}
	// TestedVersion is the newest Immich this version of the optimizer is
	// tested with: the one the end-to-end tests run and the API contract in
	// testdata describes. scripts/bump-immich.sh moves the three together,
	// and a test keeps them the same.
	TestedVersion = Version{Major: 4, Minor: 0, Patch: 0}
)

// ServerVersion asks Immich for its version. Immich answers that without
// credentials.
func ServerVersion(ctx context.Context, baseURL string, hc *http.Client) (Version, error) {
	var v Version
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/server/version", nil)
	if err != nil {
		return v, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return v, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return v, fmt.Errorf("it answered the question for its version with status %d", resp.StatusCode)
	}
	var out struct {
		Major *int `json:"major"`
		Minor *int `json:"minor"`
		Patch *int `json:"patch"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.Major == nil || out.Minor == nil {
		return v, fmt.Errorf("its answer to the question for its version is not a version: is this the address of Immich?")
	}
	v.Major, v.Minor = *out.Major, *out.Minor
	if out.Patch != nil {
		v.Patch = *out.Patch
	}
	return v, nil
}

// Check says whether the optimizer works with this Immich. An Immich that
// is too old is an error. One of a newer series than the optimizer was
// tested with gives a warning: it is expected to work, but nothing has
// shown that it does.
func (v Version) Check(library bool) (warning string, err error) {
	minimum, what := MinVersion, "the optimizer"
	if library {
		minimum, what = MinLibraryVersion, "library mode"
	}
	if v.series(minimum) < 0 {
		return "", fmt.Errorf("immich %s is too old: %s needs Immich %d.%d or later", v, what, minimum.Major, minimum.Minor)
	}
	if v.series(TestedVersion) > 0 {
		return fmt.Sprintf("Immich %s is newer than the newest this version of the optimizer was tested with (%d.%d). It is expected to work; if something does not, look for a newer version of the optimizer",
			v, TestedVersion.Major, TestedVersion.Minor), nil
	}
	return "", nil
}
