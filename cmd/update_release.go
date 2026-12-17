package cmd

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Updating from GitHub release downloads, for installs without Go. The
// release workflow (.github/workflows/release.yml) attaches
// ses_<os>_<arch>.tar.gz plus checksums.txt to every release. Names carry no
// version, so .../releases/latest/download/<name> always works.

const releaseRepo = "timae/ses"

var releaseHTTP = &http.Client{Timeout: 2 * time.Minute}

// releaseBase is overridden in tests.
var (
	releaseAPI      = "https://api.github.com/repos/" + releaseRepo
	releaseDownload = "https://github.com/" + releaseRepo + "/releases/download"
)

func releaseAssetName() string {
	return fmt.Sprintf("ses_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
}

func latestReleaseTag() (string, error) {
	req, _ := http.NewRequest("GET", releaseAPI+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ses-updater")
	resp, err := releaseHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("looking up the latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("looking up the latest release: HTTP %d", resp.StatusCode)
	}
	var r struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || r.TagName == "" {
		return "", fmt.Errorf("unexpected answer from GitHub releases")
	}
	return r.TagName, nil
}

func download(url string, limit int64) ([]byte, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "ses-updater")
	resp, err := releaseHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// installRelease downloads tag's archive for this platform, verifies it
// against checksums.txt, and atomically replaces the binary at dest.
func installRelease(tag, dest string) error {
	if dest == "" {
		return fmt.Errorf("can't find the running ses binary to replace")
	}
	name := releaseAssetName()
	sums, err := download(releaseDownload+"/"+tag+"/checksums.txt", 1<<20)
	if err != nil {
		return fmt.Errorf("release %s has no checksums (binaries are published from v1.0.1 on): %w", tag, err)
	}
	want, err := checksumFor(sums, name)
	if err != nil {
		return err
	}
	archive, err := download(releaseDownload+"/"+tag+"/"+name, 200<<20)
	if err != nil {
		return fmt.Errorf("no %s build of %s: %w", runtime.GOOS+"/"+runtime.GOARCH, tag, err)
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("checksum mismatch for %s: refusing to install", name)
	}
	bin, err := extractFile(archive, "ses")
	if err != nil {
		return err
	}

	// Write next to the target, then rename: atomic, and a running ses keeps
	// its old inode until it exits.
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".ses-update-*")
	if err != nil {
		return fmt.Errorf("can't write to %s (try with sudo, or reinstall elsewhere): %w", filepath.Dir(dest), err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// checksumFor reads a sha256sum-style file ("<hex>  <name>").
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s in the release", name)
}

// extractFile returns the contents of the file called name in a .tar.gz.
func extractFile(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(strings.NewReader(string(archive)))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s not found in the release archive", name)
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 200<<20))
		}
	}
}
