package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timae/ses/internal/model"
)

// parseCodex writes lines as a Codex rollout file and parses it directly.
func parseCodex(t *testing.T, lines ...string) *model.Session {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout-2026-12-14T19-38-52-01a275d9-b9df-7c30-bc77-c37f7218f98b.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	s := NewCodexScanner(dir)
	session, _, err := s.Parse(SessionFile{
		TranscriptPath: path, SourceType: model.SourceCodex, SourceID: "x",
		Mtime: info.ModTime().Unix(), Size: info.Size(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return session
}

const (
	codexTurnCtx = `{"timestamp":"2026-12-14T18:39:00Z","type":"turn_context","payload":{"model":"gpt-6.3-astra"}}`
	// Two responses; OpenAI-style input includes cached input.
	codexRec1 = `{"timestamp":"2026-12-14T18:39:26Z","type":"token_usage_record","payload":{"model":"gpt-6.3-astra","response_id":"r1","usage":{"input_tokens":1000,"cached_input_tokens":600,"cache_write_input_tokens":0,"output_tokens":50,"total_tokens":1050}}}`
	codexRec2 = `{"timestamp":"2026-12-14T18:39:33Z","type":"token_usage_record","payload":{"model":"gpt-6.3-astra","response_id":"r2","usage":{"input_tokens":2000,"cached_input_tokens":1800,"cache_write_input_tokens":100,"output_tokens":20,"total_tokens":2020}}}`
	// Same two responses reported again as token_count events, plus a repeat.
	codexCnt1    = `{"timestamp":"2026-12-14T18:39:27Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":50,"total_tokens":1050},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":50,"total_tokens":1050}}}}`
	codexCnt1Dup = codexCnt1
	codexCnt2    = `{"timestamp":"2026-12-14T18:39:34Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":3000,"cached_input_tokens":2400,"cache_write_input_tokens":100,"output_tokens":70,"total_tokens":3070},"last_token_usage":{"input_tokens":2000,"cached_input_tokens":1800,"cache_write_input_tokens":100,"output_tokens":20,"total_tokens":2020}}}}`
)

func checkCodexTotals(t *testing.T, s *model.Session) {
	t.Helper()
	// fresh input = (1000-600) + (2000-1800-100) = 500
	if s.InputTokens != 500 || s.CacheReadTokens != 2400 || s.CacheCreationTokens != 100 ||
		s.OutputTokens != 70 || s.APICallCount != 2 {
		t.Errorf("got in=%d read=%d write=%d out=%d calls=%d; want 500/2400/100/70/2",
			s.InputTokens, s.CacheReadTokens, s.CacheCreationTokens, s.OutputTokens, s.APICallCount)
	}
	if s.Model != "gpt-6.3-astra" {
		t.Errorf("Model = %q, want gpt-6.3-astra", s.Model)
	}
}

func TestCodexUsagePrefersRecordsOverCounts(t *testing.T) {
	// Both formats present for the same responses: must not double count.
	checkCodexTotals(t, parseCodex(t, codexTurnCtx, codexRec1, codexCnt1, codexCnt1Dup, codexRec2, codexCnt2))
}

func TestCodexUsageFallsBackToCounts(t *testing.T) {
	// Older transcripts: token_count only, with a repeated event.
	checkCodexTotals(t, parseCodex(t, codexTurnCtx, codexCnt1, codexCnt1Dup, codexCnt2))
}

func TestCodexParsesPastVeryLongLines(t *testing.T) {
	// A 3 MiB world_state line used to stop bufio.Scanner (2 MiB cap) and
	// silently drop everything after it.
	huge := `{"timestamp":"2026-12-14T18:39:10Z","type":"world_state","payload":{"blob":"` +
		strings.Repeat("x", 3*1024*1024) + `"}}`
	checkCodexTotals(t, parseCodex(t, codexTurnCtx, huge, codexRec1, codexRec2))
}
