package scanner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/timae/ses/internal/model"
)

func TestCoworkScannerUsesMetadataAndClaudeParser(t *testing.T) {
	root := t.TempDir()
	org := filepath.Join(root, "acct", "org")
	sessDir := filepath.Join(org, "local_abc")
	projDir := filepath.Join(sessDir, ".claude", "projects", "-sessions-some-vm-name")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "s1.jsonl"), []byte(usageFixture), 0644); err != nil {
		t.Fatal(err)
	}
	meta := `{"sessionId":"local_abc","cliSessionId":"s1","title":"Plan the offsite","model":"claude-opus-5-5","userSelectedFolders":["/Users/x/notes"]}`
	if err := os.WriteFile(sessDir+".json", []byte(meta), 0644); err != nil {
		t.Fatal(err)
	}
	// Subagent transcripts nest deeper and must not be picked up as sessions.
	sub := filepath.Join(projDir, "s1", "subagents")
	os.MkdirAll(sub, 0755)
	os.WriteFile(filepath.Join(sub, "agent-1.jsonl"), []byte(usageFixture), 0644)

	s := NewCoworkScanner(root)
	files, err := s.Discover()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 session file, got %d", len(files))
	}
	session, _, err := s.Parse(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if session.SourceType != model.SourceCowork {
		t.Errorf("SourceType = %q, want cowork", session.SourceType)
	}
	if session.Project != "/Users/x/notes" {
		t.Errorf("Project = %q, want selected folder", session.Project)
	}
	if got, want := session.InputTokens, int64(145); got != want {
		t.Errorf("InputTokens = %d, want %d", got, want)
	}
}
