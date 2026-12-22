//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type streamLine struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
	Ack  string         `json:"ack"`
}

// syncThrough runs the mobile app's sync request against base and returns
// the lines of the answer.
func syncThrough(t *testing.T, u *user, base string) []streamLine {
	t.Helper()
	body := `{"types":["AuthUsersV1","UsersV1","AssetsV2","AssetExifsV1","AssetMetadataV1"]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/api/sync/stream", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(u.session[0], u.session[1])
	resp, err := httpc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync through %s: status %d", base, resp.StatusCode)
	}
	var lines []streamLine
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var l streamLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("sync line is not JSON: %q", sc.Text())
		}
		lines = append(lines, l)
	}
	return lines
}

// ackAll acknowledges every line the way the app does: the last token of
// each run of same-type lines.
func ackAll(t *testing.T, u *user, base string, lines []streamLine) {
	t.Helper()
	var acks []string
	for i, l := range lines {
		if i == len(lines)-1 || lines[i+1].Type != l.Type {
			acks = append(acks, l.Ack)
		}
	}
	for _, a := range acks {
		b, _ := json.Marshal(map[string][]string{"acks": {a}})
		req, _ := http.NewRequest(http.MethodPost, base+"/api/sync/ack", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(u.session[0], u.session[1])
		resp, err := httpc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("ack %q through %s: status %d", a, base, resp.StatusCode)
		}
	}
}

// appSession is one login of the mobile app: Immich keeps the app version of
// a session, which it reads from the User-Agent.
type appSession struct {
	agent string
	token [2]string
}

func appLogin(t *testing.T, u *user, agent string) appSession {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": u.email, "password": password})
	req, _ := http.NewRequest(http.MethodPost, immichURL+"/api/auth/login", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", agent)
	resp, err := httpc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.AccessToken == "" {
		t.Fatalf("login as %s: status %d, %v", agent, resp.StatusCode, err)
	}
	return appSession{agent: agent, token: [2]string{"Authorization", "Bearer " + out.AccessToken}}
}

// firstSync runs a sync request of the app against base and returns the types
// of the lines that came. Of what the app asks for it takes the assets, their
// metadata, and the assets of albums, where Immich writes during a first sync.
func (s appSession) firstSync(t *testing.T, base string) []string {
	t.Helper()
	body := `{"types":["AuthUsersV1","UsersV1","AssetsV2","AssetMetadataV1","AlbumAssetsV2"]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/api/sync/stream", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", s.agent)
	req.Header.Set(s.token[0], s.token[1])
	resp, err := httpc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync through %s: status %d", base, resp.StatusCode)
	}
	var types []string
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var l streamLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil || l.Type == "" {
			t.Fatalf("sync through %s ended with %q after %v", base, sc.Text(), types)
		}
		types = append(types, l.Type)
	}
	return types
}

// sessions returns what Immich has on the user's sessions, by app version.
// It asks with the API key, which is no session and so changes none.
func (u *user) sessions(t *testing.T) map[string]map[string]any {
	t.Helper()
	var list []map[string]any
	must(t, u.key, http.MethodGet, "/sessions", nil, &list)
	out := map[string]map[string]any{}
	for _, s := range list {
		v, _ := s["appVersion"].(string)
		out[v] = s
	}
	return out
}

func hiddenLines(lines []streamLine) []streamLine {
	var out []streamLine
	for _, l := range lines {
		if l.Type == "AssetV2" && l.Data["visibility"] == "hidden" && l.Data["libraryId"] != nil {
			out = append(out, l)
		}
	}
	return out
}

// App sync against Immich's real sync stream: what a phone
// would receive, acknowledge and be told to delete.
func TestProxyAppSyncAddsHiddenEntries(t *testing.T) {
	u := newUser(t)
	undone := sharedDir(t)
	_, proxy := startOptimizer(t, map[string]string{"IO_MODE": "proxy"}, true, undone+":/undone")

	// One converted upload and one that is passed through unchanged.
	src := filepath.Join(mediaDir, "photo.jpg")
	status, out := u.upload(t, proxy, src, "photo.jpg", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, out["_body"])
	}
	converted := u.waitReady(t, out["id"])
	status, out = u.upload(t, proxy, filepath.Join(mediaDir, "photo.heic"), "photo.heic", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, out["_body"])
	}
	u.waitReady(t, out["id"])

	data, _ := os.ReadFile(src)
	sum := sha1.Sum(data)
	want := base64.StdEncoding.EncodeToString(sum[:])

	// Straight from Immich the phone only learns the converted checksum.
	for _, l := range syncThrough(t, u, immichURL) {
		if l.Data["checksum"] == want {
			t.Fatal("Immich itself already reports the original's checksum")
		}
	}

	// Through the proxy there is one hidden entry, with the original's checksum.
	lines := syncThrough(t, u, proxy)
	hidden := hiddenLines(lines)
	if len(hidden) != 1 {
		t.Fatalf("%d hidden entries, want 1 (only the converted asset has a marker)", len(hidden))
	}
	h := hidden[0].Data
	if h["checksum"] != want || h["ownerId"] != u.id || h["deletedAt"] != nil || h["id"] == converted.ID {
		t.Errorf("hidden entry = %v, want checksum %s and owner %s", h, want, u.id)
	}
	// The real asset is still there, unchanged.
	real := false
	for _, l := range lines {
		if l.Type == "AssetV2" && l.Data["id"] == converted.ID {
			real = l.Data["checksum"] == converted.Checksum && l.Data["visibility"] == "timeline"
		}
	}
	if !real {
		t.Error("the real asset's line is missing or was changed")
	}

	// A request about the hidden entry is answered with the real asset.
	hid, _ := h["id"].(string)
	req, _ := http.NewRequest(http.MethodGet, proxy+"/api/assets/"+hid+"/thumbnail", nil)
	req.Header.Set(u.session[0], u.session[1])
	resp, err := httpc.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("thumbnail of the hidden entry: %v %v", resp, err)
	}
	if resp != nil {
		resp.Body.Close()
	}

	// The iOS app records iCloud ids on what it takes for its assets, in one
	// batch, and that includes the hidden entry. Immich refuses a batch with
	// an id it does not know; through the proxy the batch goes in without it.
	batch := map[string]any{"items": []map[string]any{
		{"assetId": converted.ID, "key": "mobile-app", "value": map[string]any{"iCloudId": "cloud-1"}},
		{"assetId": hid, "key": "mobile-app", "value": map[string]any{"iCloudId": "cloud-1"}},
	}}
	putJSON := func(base string) int {
		b, _ := json.Marshal(batch)
		req, _ := http.NewRequest(http.MethodPut, base+"/api/assets/metadata", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(u.session[0], u.session[1])
		resp, err := httpc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := putJSON(immichURL); code < 400 {
		t.Errorf("Immich itself accepted a batch with a hidden id (status %d): the proxy's handling would not be needed", code)
	}
	if code := putJSON(proxy); code >= 300 {
		t.Errorf("the batch through the proxy: status %d", code)
	}
	var items []struct {
		Key   string         `json:"key"`
		Value map[string]any `json:"value"`
	}
	must(t, u.key, http.MethodGet, "/assets/"+converted.ID+"/metadata", nil, &items)
	cloud := false
	for _, it := range items {
		cloud = cloud || it.Key == "mobile-app" && it.Value["iCloudId"] == "cloud-1"
	}
	if !cloud {
		t.Errorf("the real asset did not get the iCloud id of the batch: %+v", items)
	}

	// The phone acknowledges everything, including the proxy's own lines.
	ackAll(t, u, proxy, lines)
	// The iCloud record is new since that sync. It comes now, and the hidden
	// entry gets a copy, sent with the entry itself so that the copy always
	// has something to belong to on the phone.
	lines = syncThrough(t, u, proxy)
	copied := false
	for _, l := range lines {
		if l.Type == "AssetMetadataV1" && l.Data["assetId"] == hid && l.Data["key"] == "mobile-app" {
			v, _ := l.Data["value"].(map[string]any)
			copied = v["iCloudId"] == "cloud-1"
		}
	}
	if !copied || len(hiddenLines(lines)) != 1 {
		t.Errorf("the hidden entry did not get a copy of the iCloud record (%d hidden entries): %+v", len(hiddenLines(lines)), lines)
	}
	// Once that is acknowledged too, Immich accepts it and the next sync has
	// nothing left to send.
	ackAll(t, u, proxy, lines)
	if again := syncThrough(t, u, proxy); len(hiddenLines(again)) != 0 {
		t.Errorf("the hidden entry was sent again after being acknowledged: %d line(s)", len(again))
	}

	// Deleting the converted asset tells the phone to drop the hidden entry too.
	must(t, u.key, http.MethodDelete, "/assets", map[string]any{"ids": []string{converted.ID}, "force": true}, nil)
	deadline := time.Now().Add(time.Minute)
	for {
		var deleted []string
		for _, l := range syncThrough(t, u, proxy) {
			if l.Type == "AssetDeleteV1" {
				id, _ := l.Data["assetId"].(string)
				deleted = append(deleted, id)
			}
		}
		if contains(deleted, converted.ID) {
			if !contains(deleted, hid) {
				t.Errorf("the hidden entry was not deleted with its asset: %v", deleted)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Immich never reported the deletion")
		}
		time.Sleep(time.Second)
	}
}

// settle syncs and acknowledges through base until Immich has nothing more
// to say about assets, as a phone that has been idle for a while.
func settle(t *testing.T, u *user, base string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	quiet := 0
	for quiet < 3 {
		lines := syncThrough(t, u, base)
		busy := false
		for _, l := range lines {
			if l.Type == "AssetV2" || l.Type == "AssetMetadataV1" || l.Type == "AssetExifV1" {
				busy = true
			}
		}
		ackAll(t, u, base, lines)
		if busy {
			quiet = 0
		} else {
			quiet++
		}
		if time.Now().After(deadline) {
			t.Fatal("Immich kept sending asset changes")
		}
		time.Sleep(time.Second)
	}
}

// Two things that reach a phone without a new marker: a phone that had
// synced without the proxy, and the trash.
func TestProxyAppSyncHealsAndFollowsTheTrash(t *testing.T) {
	u := newUser(t)
	undone := sharedDir(t)
	src := filepath.Join(mediaDir, "photo.jpg")

	// Converted by one proxy, and synced by a phone that talks to Immich
	// directly: it has seen the marker and acknowledged it, and has no
	// hidden entry.
	_, first := startOptimizer(t, map[string]string{"IO_MODE": "proxy"}, true, undone+":/undone")
	status, out := u.upload(t, first, src, "photo.jpg", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, out["_body"])
	}
	converted := u.waitReady(t, out["id"])
	settle(t, u, immichURL)

	// The phone now goes through a proxy (another one, which has no memory
	// of the upload). Nothing about the asset changes, so the sync has
	// nothing for the phone, which therefore uploads its photo again.
	_, proxy := startOptimizer(t, map[string]string{"IO_MODE": "proxy"}, true, undone+":/undone")
	if n := len(hiddenLines(syncThrough(t, u, proxy))); n != 0 {
		t.Fatalf("%d hidden entries before anything happened; the test expects none", n)
	}
	status, out = u.upload(t, proxy, src, "photo.jpg", nil)
	if status != http.StatusOK || out["status"] != "duplicate" || out["id"] != converted.ID {
		t.Fatalf("second upload: %d %s, want a duplicate of %s", status, out["_body"], converted.ID)
	}
	// That upload makes the proxy announce the marker again, and with it
	// comes the hidden entry.
	lines := syncThrough(t, u, proxy)
	hidden := hiddenLines(lines)
	if len(hidden) != 1 || hidden[0].Data["deletedAt"] != nil {
		t.Fatalf("after the second upload: %d hidden entries, want 1", len(hidden))
	}
	hid := hidden[0].Data["id"]
	ackAll(t, u, proxy, lines)
	settle(t, u, proxy)

	// hiddenAfter syncs until the hidden entry shows up again, and returns it.
	hiddenAfter := func(what string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(time.Minute)
		for {
			lines := syncThrough(t, u, proxy)
			ackAll(t, u, proxy, lines)
			if h := hiddenLines(lines); len(h) > 0 {
				if h[len(h)-1].Data["id"] != hid {
					t.Fatalf("after %s: a hidden entry with another id", what)
				}
				return h[len(h)-1].Data
			}
			if time.Now().After(deadline) {
				t.Fatalf("after %s the phone was told nothing about the hidden entry", what)
			}
			time.Sleep(time.Second)
		}
	}
	// In the trash: the hidden entry follows, so the phone does not take
	// its photo for safely backed up.
	must(t, u.key, http.MethodDelete, "/assets", map[string]any{"ids": []string{converted.ID}}, nil)
	if h := hiddenAfter("trashing"); h["deletedAt"] == nil {
		t.Errorf("the hidden entry of a trashed asset is not in the trash: %v", h)
	}
	settle(t, u, proxy)
	must(t, u.key, http.MethodPost, "/trash/restore/assets", map[string]any{"ids": []string{converted.ID}}, nil)
	if h := hiddenAfter("restoring"); h["deletedAt"] != nil {
		t.Errorf("the hidden entry of a restored asset is still in the trash: %v", h)
	}
}

// What the proxy asks Immich itself during a sync must look like the app's
// own requests. Immich compares the app version of every request with the
// session's and writes the session again when they differ. Immich 4 then
// ends a first sync that runs meanwhile, at its first album, with "could not
// serialize access due to concurrent update": the app never gets past it.
func TestProxyAppSyncLeavesTheSessionAsItIs(t *testing.T) {
	u := newUser(t)
	undone := sharedDir(t)
	_, proxy := startOptimizer(t, map[string]string{"IO_MODE": "proxy"}, true, undone+":/undone")

	// A converted asset makes the proxy ask Immich for its marker when its
	// line goes by, and an album is where Immich's first sync writes.
	status, out := u.upload(t, proxy, filepath.Join(mediaDir, "photo.jpg"), "photo.jpg", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, out["_body"])
	}
	converted := u.waitReady(t, out["id"])
	must(t, u.key, http.MethodPost, "/albums", map[string]any{"albumName": "sync", "assetIds": []string{converted.ID}}, nil)

	const version = "9.9.9"
	app := appLogin(t, u, "immich-android/"+version)
	before := u.sessions(t)[version]
	if before == nil {
		t.Skipf("this Immich keeps no app version of a session: %v", u.sessions(t))
	}

	types := app.firstSync(t, proxy)
	if len(types) == 0 || types[len(types)-1] != "SyncCompleteV1" {
		t.Errorf("the first sync through the proxy did not complete: %v", types)
	}
	if !contains(types, "AssetV2") || !contains(types, "AssetMetadataV1") {
		t.Errorf("the sync had no asset or no marker to make the proxy ask Immich: %v", types)
	}

	after := u.sessions(t)[version]
	if after == nil {
		t.Fatalf("the app's session no longer says version %s: %v", version, u.sessions(t))
	}
	for _, k := range []string{"id", "updatedAt", "deviceOS", "deviceType"} {
		if before[k] != after[k] {
			t.Errorf("the sync through the proxy changed the session's %s from %v to %v", k, before[k], after[k])
		}
	}
}
