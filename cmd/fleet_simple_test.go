package cmd

import (
	"testing"
	"time"

	"github.com/timae/ses/internal/fleet"
)

func TestParseUntil(t *testing.T) {
	// Thursday 17 Dec 2026, 22:00 local
	now := time.Date(2026, 12, 17, 22, 0, 0, 0, time.Local)
	at9 := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 9, 0, 0, 0, time.Local) }
	cases := map[string]time.Time{
		"3d":         now.Add(72 * time.Hour),
		"12h":        now.Add(12 * time.Hour),
		"90m":        now.Add(90 * time.Minute),
		"tomorrow":   at9(2026, 12, 18),
		"monday":     at9(2026, 12, 21),
		"Mon":        at9(2026, 12, 21),
		"thursday":   at9(2026, 12, 24), // today is Thursday: means next week's
		"2026-12-24": at9(2026, 12, 24),
	}
	for in, want := range cases {
		got, err := parseUntil(in, now)
		if err != nil {
			t.Errorf("parseUntil(%q): %v", in, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("parseUntil(%q) = %v, want %v", in, got, want)
		}
	}
	for _, bad := range []string{"", "soon", "2020-01-01", "-3d", "mo"} {
		if _, err := parseUntil(bad, now); err == nil {
			t.Errorf("parseUntil(%q) should fail", bad)
		}
	}
}

func TestFinishedChanges(t *testing.T) {
	tasks := []fleet.Task{
		{ID: "a", Status: fleet.StatusDone},
		{ID: "b", Status: fleet.StatusRunning},
		{ID: "c", Status: fleet.StatusFailed},
	}
	// First check: record only, never notify.
	changed, seen := finishedChanges(tasks, nil)
	if len(changed) != 0 {
		t.Fatalf("first check notified %d tasks", len(changed))
	}
	// b finishes; a and c were already announced.
	tasks[1].Status = fleet.StatusDone
	changed, _ = finishedChanges(tasks, seen)
	if len(changed) != 1 || changed[0].ID != "b" {
		t.Fatalf("changed = %+v, want only b", changed)
	}
}
