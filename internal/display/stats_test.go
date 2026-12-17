package display

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fatih/color"
	"github.com/timae/ses/internal/db"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	fn()
	w.Close()
	var buf bytes.Buffer
	io.Copy(&buf, r)
	return buf.String()
}

func TestStatsDashboardBoxAndCost(t *testing.T) {
	color.NoColor = true
	s := &db.Stats{
		Total:             2,
		MedianDurationSec: 3600,
		BySource:          []db.CountEntry{{Name: "claude", Count: 1}, {Name: "cowork", Count: 1}},
		ByModel:           []db.CountEntry{{Name: "claude-opus-5-5", Count: 2}},
		Tokens: db.TokenTotals{
			InputTokens: 1_000_000, OutputTokens: 1_000_000,
			CacheCreationTokens: 1_000_000, CacheReadTokens: 1_000_000, APICalls: 10,
		},
		TokensByModel: []db.ModelTokens{
			{Model: "claude-opus-5-5", TokenTotals: db.TokenTotals{
				InputTokens: 1_000_000, OutputTokens: 1_000_000,
				CacheCreationTokens: 1_000_000, CacheReadTokens: 1_000_000, APICalls: 9,
			}},
			{Model: "gpt-6.3-astra", TokenTotals: db.TokenTotals{InputTokens: 500, APICalls: 1}},
		},
		TokensByDay: []db.DailyUsage{},
	}
	out := captureStdout(t, func() { StatsDashboard(s) })

	// Every line of the box must be the same display width, or it renders ragged.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	want := utf8.RuneCountInString(lines[0])
	for i, l := range lines {
		if n := utf8.RuneCountInString(l); n != want {
			t.Errorf("line %d width %d, want %d: %q", i, n, want, l)
		}
	}

	for _, sub := range []string{
		"Median duration", "cowork", "Est. API cost", "$32.20", // opus-5-5: 4+20+8+0.20
		"unpriced tokens", "list prices as of",
	} {
		if !strings.Contains(out, sub) {
			t.Errorf("output missing %q", sub)
		}
	}
}

func TestFormatUSD(t *testing.T) {
	cases := map[float64]string{0: "$0.00", 3.456: "$3.46", 625.46: "$625", 12_345: "$12.3k"}
	for in, want := range cases {
		if got := formatUSD(in); got != want {
			t.Errorf("formatUSD(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatTokens(t *testing.T) {
	cases := map[int64]string{999: "999", 1500: "1.5k", 2_500_000: "2.5M", 1_800_000_000: "1.8B"}
	for in, want := range cases {
		if got := formatTokens(in); got != want {
			t.Errorf("formatTokens(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestStatsDashboardExplainsMissingTokens(t *testing.T) {
	color.NoColor = true
	for _, tc := range []struct {
		pending bool
		want    string
	}{
		{true, "ses scan"},
		{false, "No token data"},
	} {
		out := captureStdout(t, func() {
			StatsDashboard(&db.Stats{Total: 1, TokenBackfillPending: tc.pending})
		})
		if !strings.Contains(out, "TOKENS") || !strings.Contains(out, tc.want) {
			t.Errorf("pending=%v: output missing TOKENS / %q:\n%s", tc.pending, tc.want, out)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		w := utf8.RuneCountInString(lines[0])
		for i, l := range lines {
			if utf8.RuneCountInString(l) != w {
				t.Errorf("pending=%v: line %d misaligned: %q", tc.pending, i, l)
			}
		}
	}
}
