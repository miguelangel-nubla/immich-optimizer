//go:build e2e

package e2e

import (
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What the tasks of these tests write into a copy of the photo, as ExifTool
// arguments. Neither shrinks anything: the copy comes out a little larger.
const (
	// A date the photo did not have: what a task that fills in missing
	// metadata does on the way into Immich. With the other write, so that
	// a photo that has a date grows too.
	writeDate = `-DateTimeOriginal="2014:05:06 12:00:00" ` + writeSource
	// Something Immich does not read. Library mode replaces an asset only
	// with a copy that Immich reads the same date, place and camera from, so
	// a task that writes a date is refused there, whatever its size.
	writeSource = `-XMP-dc:Source="written by a task, and not read by Immich"`
)

// acceptLargerTasks writes a tasks file whose tasks write something into a
// copy of the photo (ExifTool arguments), which makes it a little larger.
// The task for .jpg accepts that (accept_larger: 64KB); the one for .jpeg
// accepts one byte more than the original, which the result is not. It
// returns the folder to mount at /custom.
func acceptLargerTasks(t *testing.T, writes string) string {
	t.Helper()
	cfg := sharedDir(t)
	// A block scalar, so the command needs no YAML quoting.
	command := `cp "{{.src_folder}}/{{.name}}.{{.extension}}" "{{.dst_folder}}/{{.name}}.{{.extension}}" && exiftool -q -m -overwrite_original ` + writes + ` "{{.dst_folder}}/{{.name}}.{{.extension}}"`
	tasks := "tasks:\n" +
		"  - name: writes\n    accept_larger: 64KB\n    command: >-\n      " + command + "\n    extensions: [jpg]\n" +
		"  - name: writes-over-the-limit\n    accept_larger: 1B\n    command: >-\n      " + command + "\n    extensions: [jpeg]\n"
	if err := os.WriteFile(filepath.Join(cfg, "tasks.yaml"), []byte(tasks), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfg
}

var acceptLargerEnv = map[string]string{"IO_TASKS_FILE": "/custom/tasks.yaml"}

func withEnv(base map[string]string, more map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// sameAsFile reports whether the asset's file is, byte for byte, the file at
// path.
func sameAsFile(t *testing.T, a asset, path string) bool {
	t.Helper()
	sum, err := base64.StdEncoding.DecodeString(a.Checksum)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sum) == fileSHA1(t, path)
}

// checkAcceptedLarger checks an asset that holds the result of the task that
// accepts a larger result: larger than the original at src, and recorded as
// a conversion of that original. With dated, it has the date the task wrote.
func checkAcceptedLarger(t *testing.T, u *user, a asset, src, source string, dated bool) {
	t.Helper()
	st, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	if a.OriginalFileName != "plain.jpg" || a.ExifInfo.Size <= st.Size() || sameAsFile(t, a, src) {
		t.Errorf("%s: stored %s of %d bytes, want the task's result, larger than the original's %d", source, a.OriginalFileName, a.ExifInfo.Size, st.Size())
	}
	if dated && (a.ExifInfo.DateTimeOriginal == nil || !strings.HasPrefix(*a.ExifInfo.DateTimeOriginal, "2014-05-06")) {
		t.Errorf("%s: the date the task wrote is not what Immich reads: %v", source, a.ExifInfo.DateTimeOriginal)
	}
	m := u.marker(t, a.ID)
	size, _ := m["latest.size"].(float64)
	if m == nil || m["original.sha1"] != fileSHA1(t, src) || m["latest.task.name"] != "writes" || m["latest.source"] != source || int64(size) != a.ExifInfo.Size {
		t.Errorf("%s: marker = %v", source, m)
	}
}

// A result that is larger than the original is uploaded when its task
// accepts it, and the original is uploaded when it is over the task's limit.
func TestProxyAcceptLarger(t *testing.T) {
	u := newUser(t)
	undone := sharedDir(t)
	_, proxy := startOptimizer(t, withEnv(acceptLargerEnv, map[string]string{"IO_MODE": "proxy"}), true, undone+":/undone", acceptLargerTasks(t, writeDate)+":/custom:ro")

	src := filepath.Join(mediaDir, "plain.jpg")
	status, out := u.upload(t, proxy, src, "plain.jpg", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload through the proxy: %d %s", status, out["_body"])
	}
	checkAcceptedLarger(t, u, u.waitReady(t, out["id"]), src, "proxy", true)

	// Over the limit: the original itself, and no record of a conversion.
	over := filepath.Join(mediaDir, "photo.jpg")
	status, out = u.upload(t, proxy, over, "photo.jpeg", nil)
	if status != http.StatusCreated {
		t.Fatalf("upload through the proxy: %d %s", status, out["_body"])
	}
	a := u.waitReady(t, out["id"])
	if a.OriginalFileName != "photo.jpeg" || !sameAsFile(t, a, over) || u.marker(t, a.ID) != nil {
		t.Errorf("over the limit: stored %s, the original %v, marker %v", a.OriginalFileName, sameAsFile(t, a, over), u.marker(t, a.ID))
	}

	audit := readLog(t, filepath.Join(undone, "audit.log"))
	if len(audit) != 3 || audit[1]["event"] != "uploaded" || audit[1]["outcome"] != "optimized" || audit[2]["event"] != "uploaded" || audit[2]["outcome"] != "unchanged" {
		t.Errorf("audit log = %v", audit)
	}
	if f := undoneFolders(t, undone); len(f) != 0 {
		t.Errorf("unexpected undone folders: %v", f)
	}
}

func TestWatcherAcceptLarger(t *testing.T) {
	u := newUser(t)
	watch, undone := sharedDir(t), sharedDir(t)
	startOptimizer(t, withEnv(acceptLargerEnv, map[string]string{"IO_MODE": "watcher", "IO_IMMICH_API_KEY": u.keyS}), false,
		watch+":/watch", undone+":/undone", acceptLargerTasks(t, writeDate)+":/custom:ro")

	src, over := filepath.Join(mediaDir, "plain.jpg"), filepath.Join(mediaDir, "photo.jpg")
	for name, from := range map[string]string{"plain.jpg": src, "photo.jpeg": over} {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		// Written under a hidden name first, as sync tools do, then renamed.
		tmp := filepath.Join(watch, "."+name+".partial")
		if err := os.WriteFile(tmp, data, 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, filepath.Join(watch, name)); err != nil {
			t.Fatal(err)
		}
	}

	deadline := time.Now().Add(2 * time.Minute)
	var got []asset
	for {
		got = u.live(t)
		if len(got) == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	if len(got) != 2 {
		t.Fatalf("%d assets in Immich, want 2", len(got))
	}
	for _, g := range got {
		a := u.waitReady(t, g.ID)
		switch a.OriginalFileName {
		case "plain.jpg":
			checkAcceptedLarger(t, u, a, src, "watcher", true)
		case "photo.jpeg":
			if !sameAsFile(t, a, over) || u.marker(t, a.ID) != nil {
				t.Errorf("over the limit: the original %v, marker %v", sameAsFile(t, a, over), u.marker(t, a.ID))
			}
		default:
			t.Errorf("unexpected asset %s", a.OriginalFileName)
		}
	}
	for _, name := range []string{"plain.jpg", "photo.jpeg"} {
		if _, err := os.Stat(filepath.Join(watch, name)); !os.IsNotExist(err) {
			t.Errorf("%s was not removed after the upload", name)
		}
	}
	if f := undoneFolders(t, undone); len(f) != 0 {
		t.Errorf("unexpected undone folders: %v", f)
	}
}

// Library mode replaces an asset with a larger result its task accepts, and
// keeps the asset when the result is over the task's limit.
func TestLibraryAcceptLarger(t *testing.T) {
	u := newUser(t)
	src, over := filepath.Join(mediaDir, "plain.jpg"), filepath.Join(mediaDir, "photo.jpg")
	a := u.add(t, "plain.jpg", nil)
	status, out := u.upload(t, immichURL, over, "photo.jpeg", nil)
	if status != http.StatusCreated {
		t.Fatalf("uploading photo.jpeg: status %d: %s", status, out["_body"])
	}
	b := u.waitReady(t, out["id"])

	logDir := sharedDir(t)
	code, output, log := runLibrary(t, u, logDir, acceptLargerEnv, acceptLargerTasks(t, writeSource)+":/custom:ro")
	if code != 0 {
		t.Fatalf("library run exited %d:\n%s", code, output)
	}

	// The larger result replaced the original, which is in the trash.
	conv := replacedBy(log, a.ID)
	if conv == "" {
		t.Fatalf("the accepted result did not replace the asset: %v\n%s", events(log, a.ID), output)
	}
	checkAcceptedLarger(t, u, u.waitReady(t, conv), src, "library", false)
	if !u.asset(t, a.ID).IsTrashed {
		t.Error("the original is not in the trash")
	}

	// Over the limit: the asset stays as it is, and is recorded as kept.
	now := u.asset(t, b.ID)
	if ev := events(log, b.ID); !contains(ev, "kept") || contains(ev, "replaced") || now.IsTrashed || now.Checksum != b.Checksum {
		t.Errorf("over the limit: events %v, trashed %v", ev, now.IsTrashed)
	}
	if contains(u.tags(t, b.ID), tagConvert) || contains(u.tags(t, conv), tagConvert) {
		t.Error("a convert tag was not removed")
	}
}
