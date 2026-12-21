package proxy

import (
	"os"
	"path/filepath"
	"testing"
)

// The task is chosen by the extension of the file on disk, so the spooled
// file takes the extension of the name the upload is converted under.
func TestRenameForGivesTheSpooledFileTheExtensionOfItsName(t *testing.T) {
	for name, want := range map[string]string{"IMG_1.HEIC": ".HEIC", "same.tmp": ".tmp", "none": "", "bad.a*b": ""} {
		src := filepath.Join(t.TempDir(), "io-proxy-src-1.tmp")
		if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		tp := &targetPart{srcPath: src}
		if err := tp.renameFor(name); err != nil {
			t.Fatal(err)
		}
		if got := filepath.Ext(tp.srcPath); got != want {
			t.Errorf("%s: extension %q, want %q", name, got, want)
		}
		if b, err := os.ReadFile(tp.srcPath); err != nil || string(b) != "x" {
			t.Errorf("%s: content %q, err %v", name, b, err)
		}
		if _, err := os.Stat(src); (err == nil) != (tp.srcPath == src) {
			t.Errorf("%s: the old file is still there, or the kept one is gone", name)
		}
	}
}
