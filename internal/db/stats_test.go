package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/timae/ses/internal/model"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func insert(t *testing.T, d *DB, src model.Source, id, project, mdl string, start time.Time, dur time.Duration, in, out int64) {
	t.Helper()
	day := start.Local().Format("2006-01-02")
	s := &model.Session{
		ShortID:      id,
		SourceType:   src,
		SourceID:     id,
		Project:      project,
		Model:        mdl,
		StartedAt:    start,
		EndedAt:      start.Add(dur),
		InputTokens:  in,
		OutputTokens: out,
		APICallCount: 1,
		UsageDays: []model.UsageDay{{
			Day: day, Model: mdl, InputTokens: in, OutputTokens: out, APICalls: 1,
		}},
	}
	if err := d.InsertSession(s, nil); err != nil {
		t.Fatal(err)
	}
}

func TestGetStatsOrderingMedianAndFilters(t *testing.T) {
	d := openTestDB(t)
	now := time.Now()

	// Three opus sessions, one sonnet; one opus session spans days (resumed).
	insert(t, d, model.SourceClaude, "a", "/p/alpha", "claude-opus-5-5", now.Add(-2*time.Hour), 10*time.Minute, 100, 10)
	insert(t, d, model.SourceClaude, "b", "/p/alpha", "claude-opus-5-5", now.Add(-3*time.Hour), 20*time.Minute, 200, 20)
	insert(t, d, model.SourceCowork, "c", "/p/beta", "claude-opus-5-5", now.Add(-4*time.Hour), 72*time.Hour, 300, 30)
	insert(t, d, model.SourceCodex, "d", "/p/beta", "claude-sonnet-5-5", now.Add(-5*time.Hour), 30*time.Minute, 1000, 100)

	s, err := d.GetStats(ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Total != 4 {
		t.Fatalf("Total = %d, want 4", s.Total)
	}
	if len(s.ByModel) != 2 || s.ByModel[0].Name != "claude-opus-5-5" || s.ByModel[0].Count != 3 {
		t.Errorf("ByModel not sorted by count: %+v", s.ByModel)
	}
	// Median of {10m, 20m, 30m, 72h} = 25m; a mean would be ~18h.
	if got, want := s.MedianDurationSec, 25*60.0; got != want {
		t.Errorf("MedianDurationSec = %v, want %v", got, want)
	}
	// TokensByModel sorted by input+output: sonnet (1100) before opus (660).
	if len(s.TokensByModel) != 2 || s.TokensByModel[0].Model != "claude-sonnet-5-5" {
		t.Errorf("TokensByModel not sorted by in+out: %+v", s.TokensByModel)
	}
	if got := s.Tokens.InputTokens; got != 1600 {
		t.Errorf("Tokens.InputTokens = %d, want 1600", got)
	}

	// Filters reach the token totals and the daily token chart.
	f, err := d.GetStats(ListFilter{Project: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if f.Tokens.InputTokens != 300 {
		t.Errorf("filtered Tokens.InputTokens = %d, want 300", f.Tokens.InputTokens)
	}
	var daySum int64
	for _, du := range f.TokensByDay {
		daySum += du.InputTokens
	}
	if daySum != 300 {
		t.Errorf("filtered TokensByDay input sum = %d, want 300", daySum)
	}

	c, err := d.GetStats(ListFilter{Source: "cowork"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 1 || c.Tokens.InputTokens != 300 {
		t.Errorf("cowork filter: Total=%d input=%d, want 1/300", c.Total, c.Tokens.InputTokens)
	}
}

func TestMedian(t *testing.T) {
	cases := []struct {
		in   []float64
		want float64
	}{
		{nil, 0},
		{[]float64{5}, 5},
		{[]float64{3, 1, 2}, 2},
		{[]float64{4, 1, 3, 2}, 2.5},
	}
	for _, c := range cases {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
