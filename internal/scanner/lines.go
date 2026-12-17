package scanner

import (
	"bufio"
	"io"
)

// maxTranscriptLine bounds a single JSONL line. Transcripts can carry very
// large lines (Codex world_state snapshots reach ~9 MB); bufio.Scanner stops
// at the first over-long line, silently dropping the rest of the file, so
// the cap is set far above anything seen in practice. The buffer starts
// small and only grows when a long line actually appears.
const maxTranscriptLine = 256 * 1024 * 1024

// NewLineScanner returns a line scanner suitable for transcript JSONL.
// Callers should check Err() after the loop.
func NewLineScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxTranscriptLine)
	return sc
}
