package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestLogIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	x := newLogIndex(path, "")
	// A log that does not exist yet knows nothing.
	if err := x.refresh(); err != nil || x.isKnown() {
		t.Fatalf("missing log: %v, known %v", err, x.isKnown())
	}
	writeLog(t, path, `{"source":"optimizer","event":"started"}
{"source":"proxy","event":"uploaded","asset":"p1","outcome":"optimized","original_sha1":"AAAA"}
{"source":"proxy","event":"uploaded","asset":"p2","outcome":"unchanged"}
{"source":"watcher","event":"duplicate","asset":"w1","outcome":"optimized","original_sha1":"bbbb"}
not json at all
{"source":"library","event":"uploaded","asset":"o1","new_asset":"n1"}
{"source":"library","event":"replaced","asset":"o1","new_asset":"n1","original_sha1":"cccc"}
{"source":"library","event":"uploaded","asset":"o2","new_asset":"n2"}
{"source":"library","event":"uploaded","asset":"o3","new_asset":"n3"}
{"source":"library","event":"rolled_back","asset":"o3","new_asset":"n3"}
{"source":"library","event":"uploaded","asset":"o4","new_asset":"n4"}
{"source":"library","event":"rollback_failed","asset":"o4","new_asset":"n4"}
{"source":"library","event":"uploaded","asset":"o5"`)
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	if !x.isKnown() {
		t.Error("conversions in the log: it should know them")
	}
	for sha, want := range map[string]string{"aaaa": "p1", "bbbb": "w1", "cccc": "n1"} {
		if got, ok := x.convertedFrom(sha); !ok || got != want {
			t.Errorf("convertedFrom(%s) = %q, %v; want %q", sha, got, ok, want)
		}
	}
	// A conversion that gave nothing smaller is not a conversion.
	if len(x.originals) != 3 {
		t.Errorf("originals = %v", x.originals)
	}
	// n2 was never finished; n4's rollback failed: both are still there.
	if got := x.pendingIDs(); len(got) != 2 || !x.pending["n2"] || !x.pending["n4"] {
		t.Errorf("pending = %v", got)
	}

	// The last line was incomplete; finishing it is picked up.
	writeLog(t, path, `,"new_asset":"n5"}
{"source":"library","event":"finalized","asset":"o2","new_asset":"n2"}
`)
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	if !x.pending["n5"] || x.pending["n2"] || len(x.pending) != 2 {
		t.Errorf("after appending: pending = %v", x.pendingIDs())
	}

	// A log that was replaced by a shorter one is read again from the start.
	if err := os.WriteFile(path, []byte(`{"source":"library","event":"full_read"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	y := newLogIndex(path, "")
	if err := y.refresh(); err != nil || !y.isKnown() || len(y.originals) != 0 {
		t.Errorf("full read only: %v, known %v", err, y.isKnown())
	}
	x.offset = 1 << 20 // as if the file had been much longer before
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
}

// Several users share one audit log: each one's index takes its own entries
// and those without a user (proxy and watcher conversions), never another
// user's.
// Uploads were looked at up to the last "uploads_checked": entries written
// after it, while a long pass ran, do not say the uploads of that time were.
func TestLogIndexLastSeenIsTheLastUploadCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	x := newLogIndex(path, "")
	writeLog(t, path, `{"time":"2026-01-01T10:00:00Z","source":"library","event":"replaced","asset":"o1","new_asset":"n1","original_sha1":"aa"}
`)
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	// A log from before the entry existed: when library mode last wrote.
	if got := x.lastSeen(); !got.Equal(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("without a check: %v", got)
	}
	writeLog(t, path, `{"time":"2026-01-01T11:00:00Z","source":"library","event":"uploads_checked"}
{"time":"2026-01-01T16:00:00Z","source":"library","event":"replaced","asset":"o2","new_asset":"n2","original_sha1":"bb"}
`)
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	if got := x.lastSeen(); !got.Equal(time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("lastSeen = %v, want the check at 11:00", got)
	}
}

func TestLogIndexPerUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	writeLog(t, path, `{"source":"proxy","event":"uploaded","asset":"p1","outcome":"optimized","original_sha1":"aaaa"}
{"source":"library","user":"alice","event":"replaced","asset":"o1","new_asset":"n1","original_sha1":"bbbb"}
{"source":"library","user":"bob","event":"replaced","asset":"o2","new_asset":"n2","original_sha1":"cccc"}
{"source":"library","user":"bob","event":"uploaded","asset":"o3","new_asset":"n3"}
{"source":"library","user":"bob","event":"full_read"}
`)
	alice, bob, carol := newLogIndex(path, "alice"), newLogIndex(path, "bob"), newLogIndex(path, "carol")
	for _, x := range []*logIndex{alice, bob, carol} {
		if err := x.refresh(); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := alice.convertedFrom("cccc"); ok {
		t.Error("alice sees bob's conversion")
	}
	if id, ok := alice.convertedFrom("bbbb"); !ok || id != "n1" {
		t.Error("alice does not see her own conversion")
	}
	if id, ok := bob.convertedFrom("aaaa"); !ok || id != "p1" {
		t.Error("a proxy conversion is not seen by everyone")
	}
	if len(alice.pendingIDs()) != 0 || len(bob.pendingIDs()) != 1 {
		t.Errorf("pending: alice %v, bob %v", alice.pendingIDs(), bob.pendingIDs())
	}
	// Bob's full read says nothing about Carol's library; the proxy
	// conversion is still something to go by for her.
	if !carol.isKnown() {
		t.Error("carol: the shared proxy conversion should count")
	}
}

// A conversion whose upload never showed a result is looked for among the
// recent uploads, but not forever: once looked for, an old one is dropped,
// so that a failed upload does not widen every later search.
func TestLogIndexForgetsLookedForUploads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	old := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339Nano)
	recent := time.Now().UTC().Format(time.RFC3339Nano)
	writeLog(t, path, `{"source":"library","event":"converted","time":"`+old+`","converted_sha1":"AAAA"}
{"source":"library","event":"converted","time":"`+recent+`","converted_sha1":"bbbb"}
`)
	x := newLogIndex(path, "")
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	sums, _ := x.uploadingSince()
	if len(sums) != 2 {
		t.Fatalf("uploading = %v", sums)
	}
	x.forgetUploading(sums, time.Now().Add(-uploadSettle))
	sums, since := x.uploadingSince()
	if len(sums) != 1 || !sums["bbbb"] || time.Since(since) > time.Minute {
		t.Errorf("after looking: %v since %v; want only the recent one", sums, since)
	}
}

// Entries of a dry run, which versions before 0.4.0 had, changed nothing and
// are not gone by.
func TestLogIndexIgnoresDryRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	x := newLogIndex(path, "")
	writeLog(t, path, `{"source":"library","event":"converted","asset":"o1","converted_sha1":"dddd","dry_run":true}
{"source":"library","event":"replaced","asset":"o1","new_asset":"n1","original_sha1":"cccc","dry_run":true}`)
	if err := x.refresh(); err != nil {
		t.Fatal(err)
	}
	if x.isKnown() || x.hasOriginals() {
		t.Errorf("known %v, originals %v", x.isKnown(), x.hasOriginals())
	}
	if sums, _ := x.uploadingSince(); len(sums) != 0 {
		t.Errorf("uploading %v", sums)
	}
}
