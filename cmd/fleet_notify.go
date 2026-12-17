package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/timae/ses/internal/fleet"
	"github.com/timae/ses/internal/fleetclient"
)

// The daemon checks the status of tasks you asked for and tells you when one
// finishes. Seen states live in ~/.ses/fleet-seen.json so each change is
// announced once; the first check only records, so joining doesn't flood you.

func fleetSeenPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ses", "fleet-seen.json")
}

// finishedChanges compares tasks with the last seen statuses and returns the
// tasks that reached done/failed since, plus the updated statuses.
func finishedChanges(tasks []fleet.Task, seen map[string]string) ([]fleet.Task, map[string]string) {
	next := make(map[string]string, len(tasks))
	var changed []fleet.Task
	for _, t := range tasks {
		next[t.ID] = t.Status
		final := t.Status == fleet.StatusDone || t.Status == fleet.StatusFailed || t.Status == fleet.StatusExpired
		if seen != nil && final && seen[t.ID] != t.Status {
			changed = append(changed, t)
		}
	}
	return changed, next
}

// checkFleetTasks is called periodically by `ses watch`; it never fails loudly.
func checkFleetTasks(quiet bool) {
	if !fleetclient.Configured() {
		return
	}
	c, err := fleetclient.Load()
	if err != nil {
		return
	}
	tasks, err := c.ListTasks("", true)
	if err != nil {
		if !quiet {
			fmt.Fprintf(os.Stderr, "fleet: %v\n", err)
		}
		return
	}
	var seen map[string]string
	if data, err := os.ReadFile(fleetSeenPath()); err == nil {
		json.Unmarshal(data, &seen)
	}
	changed, next := finishedChanges(tasks, seen)
	if data, err := json.Marshal(next); err == nil {
		os.WriteFile(fleetSeenPath(), data, 0o600)
	}
	for _, t := range changed {
		var msg string
		switch t.Status {
		case fleet.StatusDone:
			msg = "Done: " + t.Title
			if t.ResultBranch != "" {
				msg += " → " + t.ResultBranch
			}
		case fleet.StatusExpired:
			msg = "Nobody picked this up in time: " + t.Title
		default:
			msg = "Failed: " + t.Title
		}
		fmt.Printf("fleet: %s\n", msg)
		notify("ses fleet", msg)
	}
}

// notify shows a desktop notification (macOS); elsewhere the log line is it.
func notify(title, msg string) {
	if runtime.GOOS != "darwin" {
		return
	}
	esc := func(s string) string {
		return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
	}
	script := fmt.Sprintf(`display notification "%s" with title "%s"`, esc(msg), esc(title))
	exec.Command("osascript", "-e", script).Run()
}
