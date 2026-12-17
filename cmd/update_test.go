package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		candidate, current string
		want               bool
	}{
		{"v0.8.0", "v0.7.0", true},
		{"v0.7.0", "v0.7.0", false},
		// A local build past the last tag must not be "updated" back to it.
		{"v0.7.0", "v0.7.1-0.20261217210023-48d4fb1f23b5+dirty", false},
		// Newer commit on main beats an older pseudo-version.
		{"v0.7.1-0.20261218090000-aaaaaaaaaaaa", "v0.7.1-0.20261217204447-d18d94857649", true},
		{"v0.8.0", "v0.7.1-0.20261217204447-d18d94857649", true},
		{"v0.8.0", "(devel)", false},
	}
	for _, c := range cases {
		if got := isNewer(c.candidate, c.current); got != c.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", c.candidate, c.current, got, c.want)
		}
	}
}

func TestUpdatePlistIsValid(t *testing.T) {
	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("plutil not available (not macOS)")
	}
	for _, interval := range []string{
		"<dict><key>Hour</key><integer>10</integer><key>Minute</key><integer>0</integer></dict>",
		"<dict><key>Weekday</key><integer>1</integer><key>Hour</key><integer>10</integer><key>Minute</key><integer>0</integer></dict>",
	} {
		path := filepath.Join(t.TempDir(), "update.plist")
		plist := updatePlist("/Users/x/go/bin/ses", "latest", interval, "/usr/local/go/bin:/usr/bin:/bin", "/Users/x/.ses/update.log")
		if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(plutil, "-lint", path).CombinedOutput(); err != nil {
			t.Fatalf("plutil -lint: %v\n%s", err, out)
		}
		if !strings.Contains(plist, "<string>update</string>") || !strings.Contains(plist, "<string>--quiet</string>") {
			t.Error("plist does not run ses update --quiet")
		}
	}
}
