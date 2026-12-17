package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"
)

const (
	sesModule        = "github.com/timae/ses"
	updateAgentLabel = "io.timae.ses.update"
)

var (
	updateChannel string
	updateCheck   bool
	updateForce   bool
	updateQuiet   bool
	updateAuto    string
	noRestart     bool
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update ses to the latest release (or schedule automatic updates)",
	Long: `Update ses with the Go toolchain (go install), then restart the
background daemon, menu bar app and away worker if they are installed, so
they run the new version.

Channels:
  latest  newest tagged release (default)
  main    newest commit on the main branch

Automatic updates (macOS): --auto daily|weekly installs a LaunchAgent that
runs "ses update --quiet" on that schedule; --auto off removes it.`,
	Args: cobra.NoArgs,
	// Self-update never needs the index; skip opening it.
	PersistentPreRunE:  func(cmd *cobra.Command, args []string) error { return nil },
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		if updateChannel != "latest" && updateChannel != "main" {
			return fmt.Errorf("unknown channel %q (use latest or main)", updateChannel)
		}
		if updateAuto != "" {
			return scheduleUpdates(updateAuto)
		}
		return runUpdate()
	},
}

// buildVersion is the module version ses was built at: a tag such as
// v0.8.0 or a pseudo-version for go install @main, and "(devel)" for a
// local go build.
func buildVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

func runUpdate() error {
	logf := func(format string, a ...any) {
		if !updateQuiet {
			fmt.Printf(format, a...)
		}
	}

	// Update the way ses was installed: with go install if this binary lives
	// in Go's install dir, otherwise from the release download.
	goBin, _ := exec.LookPath("go")
	fromRelease := goBin == "" || selfPath() == "" || filepath.Dir(selfPath()) != goInstallDir(goBin)
	if fromRelease && updateChannel == "main" {
		if goBin == "" {
			return fmt.Errorf("the main channel builds from source and needs Go (https://go.dev/dl); releases update without it")
		}
		fromRelease = false
	}

	current := buildVersion()
	var latest string
	var err error
	if fromRelease {
		latest, err = latestReleaseTag()
	} else {
		latest, err = resolveVersion(goBin, updateChannel)
	}
	if err != nil {
		return err
	}

	newer := isNewer(latest, current)

	if updateCheck {
		switch {
		case newer:
			fmt.Printf("Update available: %s → %s (%s). Run: ses update\n", current, latest, updateChannel)
		case !semver.IsValid(current):
			fmt.Printf("ses %s is a local build. Newest on %s: %s\n", current, updateChannel, latest)
		default:
			fmt.Printf("ses %s is up to date (newest on %s: %s).\n", current, updateChannel, latest)
		}
		return nil
	}

	if !newer && !updateForce {
		logf("ses %s is up to date (newest on %s: %s).\n", current, updateChannel, latest)
		if semver.Compare(current, latest) > 0 {
			logf("Your build is newer than that; ses update --force would install the older %s.\n", latest)
		}
		return nil
	}

	logf("Updating ses %s → %s …\n", current, latest)
	if fromRelease {
		if err := installRelease(latest, selfPath()); err != nil {
			return err
		}
		restartAgents(logf)
		reportUpdated(current, latest)
		return nil
	}
	if out, err := goInstall(goBin, "cmd/ses", latest, false); err != nil {
		return fmt.Errorf("go install failed: %v\n%s", err, out)
	}

	installDir := goInstallDir(goBin)
	// The menu bar app is a separate binary (CGo); update it only if present.
	if _, err := os.Stat(filepath.Join(installDir, "ses-menu")); err == nil {
		if out, err := goInstall(goBin, "cmd/ses-menu", latest, true); err != nil {
			fmt.Fprintf(os.Stderr, "warning: ses-menu update failed: %v\n%s", err, out)
		} else {
			logf("Updated ses-menu.\n")
		}
	}

	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		if filepath.Dir(exe) != installDir {
			fmt.Fprintf(os.Stderr, "note: the new ses is in %s, but you ran %s; put %s first on your PATH.\n",
				installDir, exe, installDir)
		}
	}

	restartAgents(logf)

	reportUpdated(current, latest)
	return nil
}

// isNewer reports whether candidate is a later version than current. Tags
// and pseudo-versions (v0.7.1-0.<timestamp>-<hash>) order correctly under
// semver; build metadata such as "+dirty" is ignored. An unversioned
// "(devel)" build is never treated as older, so it's only replaced with --force.
func isNewer(candidate, current string) bool {
	if !semver.IsValid(current) {
		return false
	}
	return semver.Compare(candidate, current) > 0
}

// selfPath is the real path of the running ses binary ("" if unknown).
func selfPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// restartAgents restarts loaded LaunchAgents: they keep the old binary in memory.
func restartAgents(logf func(string, ...any)) {
	if noRestart || runtime.GOOS != "darwin" {
		return
	}
	for _, label := range []string{launchAgentLabel, menuAgentLabel, awayAgentLabel} {
		if agentLoaded(label) {
			if err := exec.Command("launchctl", "kickstart", "-k", serviceTarget(label)).Run(); err == nil {
				logf("Restarted %s.\n", label)
			}
		}
	}
}

func reportUpdated(current, latest string) {
	if updateQuiet {
		fmt.Printf("updated ses %s → %s\n", current, latest) // one line for the log
		return
	}
	color.New(color.FgGreen).Printf("ses is now %s.\n", latest)
}

// resolveVersion asks the module proxy which version a channel points at.
func resolveVersion(goBin, channel string) (string, error) {
	c := exec.Command(goBin, "list", "-m", "-json", sesModule+"@"+channel)
	c.Dir = os.TempDir() // outside any module, so a local go.mod can't interfere
	out, err := c.Output()
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return "", fmt.Errorf("looking up %s@%s: %s", sesModule, channel, msg)
	}
	var m struct{ Version string }
	if err := json.Unmarshal(out, &m); err != nil || m.Version == "" {
		return "", fmt.Errorf("unexpected answer from go list: %s", out)
	}
	return m.Version, nil
}

func goInstall(goBin, pkg, version string, cgo bool) ([]byte, error) {
	c := exec.Command(goBin, "install", sesModule+"/"+pkg+"@"+version)
	c.Dir = os.TempDir()
	c.Env = os.Environ()
	if cgo {
		c.Env = append(c.Env, "CGO_ENABLED=1")
	}
	return c.CombinedOutput()
}

// goInstallDir is where go install puts binaries: GOBIN, else GOPATH/bin.
func goInstallDir(goBin string) string {
	out, err := exec.Command(goBin, "env", "GOBIN", "GOPATH").Output()
	if err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
			return strings.TrimSpace(lines[0])
		}
		if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
			return filepath.Join(strings.Split(strings.TrimSpace(lines[1]), string(os.PathListSeparator))[0], "bin")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "go", "bin")
}

func agentLoaded(label string) bool {
	return exec.Command("launchctl", "print", serviceTarget(label)).Run() == nil
}

func updateAgentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", updateAgentLabel+".plist")
}

// scheduleUpdates installs or removes the LaunchAgent that runs
// "ses update --quiet" daily or weekly.
func scheduleUpdates(when string) error {
	if when == "off" {
		bootoutAgent(updateAgentLabel)
		if err := os.Remove(updateAgentPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Println("Automatic updates turned off.")
		return nil
	}
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("--auto is macOS-only; elsewhere schedule \"ses update --quiet\" with cron or a systemd timer")
	}

	// Run at 10:00 local time; weekly on Mondays. launchd runs a missed
	// slot after wake, so a sleeping laptop still updates.
	var interval string
	switch when {
	case "daily":
		interval = "<dict><key>Hour</key><integer>10</integer><key>Minute</key><integer>0</integer></dict>"
	case "weekly":
		interval = "<dict><key>Weekday</key><integer>1</integer><key>Hour</key><integer>10</integer><key>Minute</key><integer>0</integer></dict>"
	default:
		return fmt.Errorf("unknown schedule %q (use daily, weekly or off)", when)
	}

	bin, err := sesBinary()
	if err != nil {
		return fmt.Errorf("finding ses binary: %w", err)
	}
	// launchd starts jobs with a minimal PATH; include the go toolchain if
	// there is one (installs from a release download don't need it).
	path := "/usr/bin:/bin:/usr/sbin:/sbin"
	if goBin, err := exec.LookPath("go"); err == nil {
		path = filepath.Dir(goBin) + ":" + path
	}

	home, _ := os.UserHomeDir()
	logPath := filepath.Join(home, ".ses", "update.log")
	os.MkdirAll(filepath.Dir(logPath), 0o755)

	plist := updatePlist(bin, updateChannel, interval, path, logPath)

	plistPath := updateAgentPath()
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("writing plist: %w", err)
	}
	if err := bootstrapAgent(plistPath, updateAgentLabel); err != nil {
		return fmt.Errorf("loading LaunchAgent: %w", err)
	}

	color.New(color.FgGreen).Printf("Automatic updates on: %s, channel %s.\n", when, updateChannel)
	fmt.Printf("  Plist: %s\n  Log:   %s\n", plistPath, logPath)
	fmt.Println("Turn off with: ses update --auto off")
	return nil
}

// updatePlist renders the LaunchAgent that runs "ses update --quiet".
func updatePlist(bin, channel, interval, path, logPath string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>%s</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
        <string>update</string>
        <string>--quiet</string>
        <string>--channel</string>
        <string>%s</string>
    </array>
    <key>StartCalendarInterval</key>
    %s
    <key>EnvironmentVariables</key>
    <dict>
        <key>PATH</key>
        <string>%s</string>
    </dict>
    <key>StandardOutPath</key>
    <string>%s</string>
    <key>StandardErrorPath</key>
    <string>%s</string>
    <key>ProcessType</key>
    <string>Background</string>
</dict>
</plist>
`, updateAgentLabel, bin, channel, interval, path, logPath, logPath)
}

func init() {
	updateCmd.Flags().StringVar(&updateChannel, "channel", "latest", "latest (tagged release) or main (newest commit)")
	updateCmd.Flags().BoolVar(&updateCheck, "check", false, "only report whether an update is available")
	updateCmd.Flags().BoolVar(&updateForce, "force", false, "reinstall even if already up to date")
	updateCmd.Flags().BoolVar(&updateQuiet, "quiet", false, "print only a one-line result (for scheduled runs)")
	updateCmd.Flags().BoolVar(&noRestart, "no-restart", false, "don't restart the daemon, menu bar app or away worker afterwards")
	updateCmd.Flags().StringVar(&updateAuto, "auto", "", "schedule automatic updates: daily, weekly or off (macOS)")
	rootCmd.AddCommand(updateCmd)
}
