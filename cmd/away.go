package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/timae/ses/internal/db"
	"github.com/timae/ses/internal/fleet"
	"github.com/timae/ses/internal/fleetclient"
	"github.com/timae/ses/internal/model"
	"github.com/timae/ses/internal/redact"
	"github.com/timae/ses/internal/scanner"
	"github.com/timae/ses/internal/worker"
)

const awayAgentLabel = "io.timae.ses.away"

var (
	awayInstall    bool
	awayUninstall  bool
	awayUntil      string
	awayForeground bool
)

var awayCmd = &cobra.Command{
	Use:   "away",
	Short: "Lend this machine to your team while you're out (experimental, fleet)",
	Long: `Turn on away mode: while you're out, this machine takes tasks your
team asked for with 'ses ask', runs Claude Code headlessly under your own
login, pushes a result branch and reports back.

Defaults that need no setup:
  - only repos you've already worked on from this machine (from the ses index)
  - at most 2M weighted tokens per day, restricted tool permissions
  - runs in the background (macOS) and survives restarts

  ses away                   on until you run 'ses back'
  ses away --until monday    or: 3d, 12h, tomorrow, 2026-12-24
  ses back                   stop now (also stops a running task)

Change the defaults with 'ses away config'; see what ran with 'ses away status'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// The LaunchAgent of older versions ran plain "ses away": keep that
		// meaning the worker loop when launchd starts us.
		if os.Getenv("XPC_SERVICE_NAME") == awayAgentLabel {
			return runAwayWorker()
		}
		if awayInstall {
			return installAwayDaemon()
		}
		if awayUninstall {
			return uninstallAwayDaemon()
		}
		return startAway(cmd)
	},
}

var awayRunCmd = &cobra.Command{
	Use:    "run",
	Short:  "Run the worker loop in the foreground",
	Hidden: true,
	RunE:   func(cmd *cobra.Command, args []string) error { return runAwayWorker() },
}

var backCmd = &cobra.Command{
	Use:   "back",
	Short: "End away mode now (experimental, fleet)",
	RunE:  func(cmd *cobra.Command, args []string) error { return awayOffCmd.RunE(cmd, args) },
}

// startAway is the one-command setup: allowlist defaults, enable, schedule
// the end, and start the background worker.
func startAway(cmd *cobra.Command) error {
	if !fleetclient.Configured() {
		return fmt.Errorf("join a fleet first: run the `ses fleet join …` command from your invite")
	}
	p, err := worker.LoadPolicy()
	if err != nil {
		return err
	}
	if len(p.ReposAllowed) == 0 {
		repos := localRepos()
		if len(repos) == 0 {
			return fmt.Errorf("found no repos you've worked on from this machine; allow some with: ses away config --allow-repo <repo or org URL>")
		}
		p.ReposAllowed = repos
	}
	p.Until = ""
	until := ""
	if awayUntil != "" {
		t, err := parseUntil(awayUntil, time.Now())
		if err != nil {
			return err
		}
		p.Until = t.Format(time.RFC3339)
		until = t.Format("Mon 2 Jan 15:04")
	}
	p.Enabled = true
	if err := worker.SavePolicy(p); err != nil {
		return err
	}
	os.Remove(p.StopFile())

	green := color.New(color.FgGreen)
	if until != "" {
		green.Printf("Away mode on until %s.\n", until)
	} else {
		green.Println("Away mode on until you run `ses back`.")
	}
	fmt.Printf("Taking tasks for %d repo(s): %s\n", len(p.ReposAllowed), summarizeList(p.ReposAllowed, 4))
	fmt.Printf("Daily cap %s tokens. Everything that runs is logged in %s.\n",
		fmtTokenCount(p.MaxTokensPerDay), filepath.Join(p.Workdir, "audit.jsonl"))

	if runtime.GOOS == "darwin" && !awayForeground {
		return installAwayDaemon()
	}
	fmt.Println("Running in the foreground; Ctrl+C or `ses back` to stop.")
	return runAwayWorker()
}

// localRepos returns the origin remotes of projects this machine has
// sessions for: the default allowlist ("repos you've already worked on").
func localRepos() []string {
	sessions, err := store.ListSessions(db.ListFilter{Limit: 100000})
	if err != nil {
		return nil
	}
	seenDir := map[string]bool{}
	seenRepo := map[string]bool{}
	var out []string
	for _, s := range sessions {
		dir := s.CWD
		if dir == "" {
			dir = s.Project
		}
		if dir == "" || seenDir[dir] {
			continue
		}
		seenDir[dir] = true
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		remote, err := gitOut(dir, "remote", "get-url", "origin")
		if err != nil || remote == "" {
			continue
		}
		key := fleet.CanonicalRepo(remote)
		if key == "" || seenRepo[key] {
			continue
		}
		seenRepo[key] = true
		out = append(out, remote)
	}
	sort.Strings(out)
	return out
}

func summarizeList(items []string, n int) string {
	short := make([]string, 0, n)
	for i, it := range items {
		if i == n {
			short = append(short, fmt.Sprintf("+%d more", len(items)-n))
			break
		}
		short = append(short, fleet.CanonicalRepo(it))
	}
	return strings.Join(short, ", ")
}

// parseUntil understands durations (3d, 12h, 90m), weekday names (monday,
// mon: the next one, 09:00), "tomorrow" (09:00), dates (2026-12-24, 09:00)
// and RFC 3339 times.
func parseUntil(s string, now time.Time) (time.Time, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	at9 := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), 9, 0, 0, 0, now.Location())
	}
	if strings.HasSuffix(v, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(v, "d")); err == nil && n > 0 {
			return now.Add(time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return now.Add(d), nil
	}
	if v == "tomorrow" {
		return at9(now.AddDate(0, 0, 1)), nil
	}
	for name, wd := range dayNamesLong {
		if v == name || (len(v) >= 3 && strings.HasPrefix(name, v)) {
			days := (int(wd) - int(now.Weekday()) + 7) % 7
			if days == 0 {
				days = 7 // "monday" on a Monday means next week
			}
			return at9(now.AddDate(0, 0, days)), nil
		}
	}
	if d, err := time.ParseInLocation("2006-01-02", v, now.Location()); err == nil {
		t := at9(d)
		if !t.After(now) {
			return time.Time{}, fmt.Errorf("%s is in the past", s)
		}
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil && t.After(now) {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("can't read --until %q (try 3d, 12h, monday, tomorrow or 2026-12-24)", s)
}

var dayNamesLong = map[string]time.Weekday{
	"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
}

func runAwayWorker() error {
	p, err := worker.LoadPolicy()
	if err != nil {
		return err
	}
	// Exit cleanly (status 0) when there's nothing to do, so launchd's
	// KeepAlive{SuccessfulExit:false} doesn't restart us in a loop.
	if !p.Enabled {
		fmt.Println("away mode is off (ses away to turn it on)")
		return nil
	}
	if _, err := os.Stat(p.StopFile()); err == nil {
		fmt.Printf("STOP file present (%s); ses away to turn away mode back on\n", p.StopFile())
		return nil
	}
	if p.Expired(time.Now()) {
		p.Enabled, p.Until = false, ""
		worker.SavePolicy(p)
		fmt.Println("away time is over; switched off")
		return nil
	}
	client, err := fleetclient.Load()
	if err != nil {
		return err
	}

	// Heartbeats from the worker include local usage rollups so the seat's
	// capacity stays current on the board while its owner is away.
	worker.SetHeartbeatFunc(func(c *fleetclient.Client, ws fleet.WorkerStatus) error {
		hb, err := fleetclient.BuildHeartbeat(store, rootVersion(), ws)
		if err != nil {
			return err
		}
		return c.Heartbeat(hb)
	})

	hooks := worker.Hooks{
		ConsumeHandoff:     consumeHandoffContext,
		ShareResultSession: shareResultSession,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return worker.Run(ctx, client, p, hooks)
}

// consumeHandoffContext claims a single-use handoff URL and renders the same
// context blob a human recipient of `ses resume --from` would get.
func consumeHandoffContext(rawURL string) (string, error) {
	base, id, err := parseShareURL(rawURL)
	if err != nil {
		return "", err
	}
	share, err := consumeHandoff(base, id)
	if err != nil {
		return "", err
	}
	savedPath, _ := saveHandoff(share)
	return buildHandoffContextBlob(share, toModelMessages(share.Messages), savedPath), nil
}

// shareResultSession indexes the headless run's transcript and uploads a
// redacted snapshot share so the enqueuer can read what happened.
func shareResultSession(sessionID, title string) (string, error) {
	// Optional: results also travel with the task (branch + summary). Without
	// a share server there's simply no transcript link.
	if _, err := loadShareConfig(); err != nil {
		return "", nil
	}
	home, _ := os.UserHomeDir()
	claudeHome := filepath.Join(home, ".claude")

	// The headless run just wrote its transcript; index it.
	cs := scanner.NewClaudeScanner(claudeHome)
	files, err := cs.Discover()
	if err != nil {
		return "", err
	}
	for _, sf := range files {
		if sf.SourceID != sessionID {
			continue
		}
		session, messages, err := cs.Parse(sf)
		if err != nil {
			return "", fmt.Errorf("parsing result transcript: %w", err)
		}
		if err := store.InsertSession(session, messages); err != nil {
			return "", fmt.Errorf("indexing result session: %w", err)
		}
		scrubbed, report := redact.Redact(transcriptMessages(messages), redact.Options{Mode: redact.ModeDefault})
		name := "fleet result: " + title
		return uploadShare(session, scrubbed, report, redact.ModeDefault, name, "7d")
	}
	return "", fmt.Errorf("transcript for session %s not found under %s", sessionID, claudeHome)
}

// transcriptMessages drops tool_use placeholder messages, mirroring what
// loadTranscript feeds the share path.
func transcriptMessages(in []model.Message) []model.Message {
	out := make([]model.Message, 0, len(in))
	for _, m := range in {
		if m.Role == "user" || m.Role == "assistant" || m.Role == "tool_result" {
			out = append(out, m)
		}
	}
	return out
}

// --- on / off / status / config ---------------------------------------------

var awayOnCmd = &cobra.Command{
	Use:   "on",
	Short: "Enable the worker (clears the STOP kill switch)",
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := worker.LoadPolicy()
		if err != nil {
			return err
		}
		p.Enabled = true
		if err := worker.SavePolicy(p); err != nil {
			return err
		}
		os.Remove(p.StopFile())
		fmt.Println("Worker enabled. Run `ses away` (foreground) or `ses away --install` (daemon).")
		return nil
	},
}

var awayOffCmd = &cobra.Command{
	Use:   "off",
	Short: "Stop the worker immediately (kill switch)",
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := worker.LoadPolicy()
		if err != nil {
			return err
		}
		p.Enabled = false
		if err := worker.SavePolicy(p); err != nil {
			return err
		}
		if err := os.MkdirAll(p.Workdir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p.StopFile(), []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
			return err
		}
		// A daemonized worker would exit and be restarted by launchd in a
		// stopped loop; boot it out entirely.
		if runtime.GOOS == "darwin" {
			bootoutAgent(awayAgentLabel)
		}
		color.New(color.FgYellow).Println("Away mode off.")
		fmt.Println("A task in flight is stopped and goes back to the queue for someone else.")
		return nil
	},
}

var awayStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show worker policy, daemon state, and recent activity",
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := worker.LoadPolicy()
		if err != nil {
			return err
		}
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		}
		if _, err := os.Stat(p.StopFile()); err == nil {
			state += " (STOP file present)"
		}
		fmt.Printf("Worker:        %s\n", state)
		fmt.Printf("Repos allowed: %v\n", p.ReposAllowed)
		fmt.Printf("Daily cap:     %s weighted tokens\n", fmtTokenCount(p.MaxTokensPerDay))
		if len(p.Windows) > 0 {
			fmt.Printf("Windows:       %v\n", p.Windows)
		} else {
			fmt.Printf("Windows:       always\n")
		}
		fmt.Printf("Task timeout:  %dm\n", p.TaskTimeoutMinutes)
		fmt.Printf("Allowed tools: %s\n", p.AllowedTools)
		fmt.Printf("Config:        %s\n", worker.PolicyPath())
		fmt.Printf("Audit log:     %s\n", filepath.Join(p.Workdir, "audit.jsonl"))

		if entries := worker.RecentAudit(p.Workdir, 10); len(entries) > 0 {
			fmt.Println("\nRecent activity:")
			for _, e := range entries {
				line := fmt.Sprintf("  %s  %-16s", e.At.Format("2006-01-02 15:04"), e.Event)
				if e.TaskID != "" {
					line += " " + e.TaskID
				}
				if e.TokensUsed > 0 {
					line += fmt.Sprintf(" (%s tokens)", fmtTokenCount(e.TokensUsed))
				}
				if e.Error != "" {
					line += " — " + e.Error
				}
				fmt.Println(line)
			}
		}
		return nil
	},
}

var (
	cfgAllowRepos   []string
	cfgMaxPerDay    int64
	cfgWindows      []string
	cfgTools        string
	cfgTimeout      int
	cfgClearRepos   bool
	cfgClearWindows bool
)

var awayConfigCmd = &cobra.Command{
	Use:   "config",
	Short: "Set the worker policy (repo allowlist, caps, schedule)",
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := worker.LoadPolicy()
		if err != nil {
			return err
		}
		if cfgClearRepos {
			p.ReposAllowed = nil
		}
		p.ReposAllowed = append(p.ReposAllowed, cfgAllowRepos...)
		if cfgClearWindows {
			p.Windows = nil
		}
		p.Windows = append(p.Windows, cfgWindows...)
		if cmd.Flags().Changed("max-tokens-per-day") {
			p.MaxTokensPerDay = cfgMaxPerDay
		}
		if cmd.Flags().Changed("allowed-tools") {
			p.AllowedTools = cfgTools
		}
		if cmd.Flags().Changed("timeout") {
			p.TaskTimeoutMinutes = cfgTimeout
		}
		if err := worker.SavePolicy(p); err != nil {
			return err
		}
		fmt.Printf("Policy saved to %s\n", worker.PolicyPath())
		return nil
	},
}

// --- LaunchAgent ---------------------------------------------------------------

func awayAgentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", awayAgentLabel+".plist")
}

func installAwayDaemon() error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("daemon install is only supported on macOS (run `ses away` under systemd on Linux)")
	}
	p, err := worker.LoadPolicy()
	if err != nil {
		return err
	}
	if !p.Enabled {
		return fmt.Errorf("turn away mode on first: ses away")
	}
	if len(p.ReposAllowed) == 0 {
		return fmt.Errorf("no repos allowed: ses away config --allow-repo <repo or org URL>")
	}
	bin, err := sesBinary()
	if err != nil {
		return fmt.Errorf("finding ses binary: %w", err)
	}
	home, _ := os.UserHomeDir()
	logPath := filepath.Join(home, ".ses", "away.log")

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>%s</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
        <string>away</string>
        <string>run</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <dict>
        <key>SuccessfulExit</key>
        <false/>
    </dict>
    <key>StandardOutPath</key>
    <string>%s</string>
    <key>StandardErrorPath</key>
    <string>%s</string>
    <key>ProcessType</key>
    <string>Background</string>
</dict>
</plist>
`, awayAgentLabel, bin, logPath, logPath)

	plistPath := awayAgentPath()
	bootoutAgent(awayAgentLabel)
	if err := os.MkdirAll(filepath.Dir(plistPath), 0755); err != nil {
		return fmt.Errorf("creating LaunchAgents dir: %w", err)
	}
	if err := os.WriteFile(plistPath, []byte(plist), 0644); err != nil {
		return fmt.Errorf("writing plist: %w", err)
	}
	if err := bootstrapAgent(plistPath, awayAgentLabel); err != nil {
		return fmt.Errorf("loading LaunchAgent: %w", err)
	}

	fmt.Printf("Running in the background (log: %s). Stop any time with `ses back`.\n", logPath)
	return nil
}

func uninstallAwayDaemon() error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("daemon uninstall is only supported on macOS")
	}
	plistPath := awayAgentPath()
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		fmt.Println("Worker daemon is not installed.")
		return nil
	}
	bootoutAgent(awayAgentLabel)
	if err := os.Remove(plistPath); err != nil {
		return fmt.Errorf("removing plist: %w", err)
	}
	color.New(color.FgYellow).Println("Worker daemon uninstalled.")
	return nil
}

func init() {
	awayCmd.Flags().StringVar(&awayUntil, "until", "", "end away mode by itself: 3d, 12h, monday, tomorrow, 2026-12-24")
	awayCmd.Flags().BoolVar(&awayForeground, "foreground", false, "run in this terminal instead of in the background")
	awayCmd.Flags().BoolVar(&awayInstall, "install", false, "install the background worker (done by ses away)")
	awayCmd.Flags().BoolVar(&awayUninstall, "uninstall", false, "remove the background worker")
	awayCmd.Flags().MarkHidden("install")
	awayCmd.Flags().MarkHidden("uninstall")

	awayConfigCmd.Flags().StringSliceVar(&cfgAllowRepos, "allow-repo", nil, "repo URL prefix to allow (repeatable)")
	awayConfigCmd.Flags().BoolVar(&cfgClearRepos, "clear-repos", false, "reset the repo allowlist before applying --allow-repo")
	awayConfigCmd.Flags().Int64Var(&cfgMaxPerDay, "max-tokens-per-day", 2_000_000, "weighted token cap per local day")
	awayConfigCmd.Flags().StringSliceVar(&cfgWindows, "window", nil, `time window like "Sat 00:00-24:00" (repeatable; empty = always)`)
	awayConfigCmd.Flags().BoolVar(&cfgClearWindows, "clear-windows", false, "reset windows before applying --window")
	awayConfigCmd.Flags().StringVar(&cfgTools, "allowed-tools", "", "--allowedTools value passed to claude")
	awayConfigCmd.Flags().IntVar(&cfgTimeout, "timeout", 90, "per-task timeout in minutes")

	awayOnCmd.Hidden = true // ses away does this
	awayOffCmd.Short = "End away mode now (same as ses back)"
	awayCmd.AddCommand(awayOnCmd, awayOffCmd, awayStatusCmd, awayConfigCmd, awayRunCmd)
	rootCmd.AddCommand(awayCmd, backCmd)
}
