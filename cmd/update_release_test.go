package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func fakeReleases(t *testing.T, tag string, archive []byte, sum string) {
	t.Helper()
	name := releaseAssetName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/releases/latest":
			fmt.Fprintf(w, `{"tag_name":%q}`, tag)
		case "/dl/" + tag + "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\nffff  ses_other.tar.gz\n", sum, name)
		case "/dl/" + tag + "/" + name:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldAPI, oldDL := releaseAPI, releaseDownload
	releaseAPI, releaseDownload = srv.URL+"/api", srv.URL+"/dl"
	t.Cleanup(func() { releaseAPI, releaseDownload = oldAPI, oldDL })
}

func TestInstallReleaseReplacesBinary(t *testing.T) {
	archive := tarGz(t, map[string]string{"ses": "NEW BINARY", "README.md": "x"})
	h := sha256.Sum256(archive)
	fakeReleases(t, "v9.9.9", archive, hex.EncodeToString(h[:]))

	tag, err := latestReleaseTag()
	if err != nil || tag != "v9.9.9" {
		t.Fatalf("latestReleaseTag = %q, %v", tag, err)
	}
	dest := filepath.Join(t.TempDir(), "ses")
	os.WriteFile(dest, []byte("OLD"), 0o755)
	if err := installRelease(tag, dest); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != "NEW BINARY" {
		t.Errorf("binary not replaced: %q", got)
	}
	if info, _ := os.Stat(dest); info.Mode().Perm()&0o100 == 0 {
		t.Error("new binary is not executable")
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".ses-update-*"))
	if len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

func TestInstallReleaseRejectsBadChecksum(t *testing.T) {
	archive := tarGz(t, map[string]string{"ses": "TAMPERED"})
	fakeReleases(t, "v9.9.9", archive, strings.Repeat("0", 64))
	dest := filepath.Join(t.TempDir(), "ses")
	os.WriteFile(dest, []byte("OLD"), 0o755)
	err := installRelease("v9.9.9", dest)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want checksum mismatch", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "OLD" {
		t.Error("binary was replaced despite a bad checksum")
	}
}

func TestInstallReleaseMissingPlatform(t *testing.T) {
	fakeReleases(t, "v9.9.9", nil, "abc")
	err := installRelease("v1.0.0", filepath.Join(t.TempDir(), "ses")) // no such tag on the fake
	if err == nil {
		t.Fatal("expected an error for a release without binaries")
	}
}
