package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/timae/ses/internal/scanner"
)

var scanFull bool
var claudeHome string
var codexHome string
var coworkHome string

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Import sessions from Claude Code, Codex CLI and Claude desktop (Cowork)",
	RunE: func(cmd *cobra.Command, args []string) error {
		var scanners []scanner.Scanner

		if _, err := os.Stat(claudeHome); err == nil {
			scanners = append(scanners, scanner.NewClaudeScanner(claudeHome))
		}
		if _, err := os.Stat(codexHome); err == nil {
			scanners = append(scanners, scanner.NewCodexScanner(codexHome))
		}

		if _, err := os.Stat(coworkHome); err == nil {
			scanners = append(scanners, scanner.NewCoworkScanner(coworkHome))
		}

		if len(scanners) == 0 {
			return fmt.Errorf("no session sources found (checked %s, %s, %s)", claudeHome, codexHome, coworkHome)
		}

		full := scanFull
		backfill := tokenBackfillPending()
		if backfill {
			fmt.Println("Re-parsing all transcripts once to backfill token usage…")
			full = true
		}

		orch := scanner.NewOrchestrator(store, scanners...)
		newCount, updatedCount, err := orch.Scan(full)
		if err != nil {
			return err
		}
		if backfill {
			store.SetMeta("token_backfill", "done")
		}

		fmt.Printf("Scan complete: %d new, %d updated\n", newCount, updatedCount)
		return nil
	},
}

// tokenBackfillPending reports whether an upgrade asked for every transcript
// to be re-read once (set by a schema migration, cleared after a full scan).
func tokenBackfillPending() bool {
	v, _ := store.GetMeta("token_backfill")
	return v == "pending"
}

// defaultScanners returns scanners for every source present at its default location.
func defaultScanners() []scanner.Scanner {
	home, _ := os.UserHomeDir()
	var out []scanner.Scanner
	if dir := filepath.Join(home, ".claude"); dirExists(dir) {
		out = append(out, scanner.NewClaudeScanner(dir))
	}
	if dir := filepath.Join(home, ".codex"); dirExists(dir) {
		out = append(out, scanner.NewCodexScanner(dir))
	}
	if dir := filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions"); dirExists(dir) {
		out = append(out, scanner.NewCoworkScanner(dir))
	}
	return out
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func init() {
	home, _ := os.UserHomeDir()
	scanCmd.Flags().BoolVar(&scanFull, "full", false, "re-import all sessions (ignore cache)")
	scanCmd.Flags().StringVar(&claudeHome, "claude-home", filepath.Join(home, ".claude"), "Claude Code data directory")
	scanCmd.Flags().StringVar(&codexHome, "codex-home", filepath.Join(home, ".codex"), "Codex CLI data directory")
	scanCmd.Flags().StringVar(&coworkHome, "cowork-home",
		filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions"),
		"Claude desktop app Cowork sessions directory")
	rootCmd.AddCommand(scanCmd)
}
