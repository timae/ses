package display

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fatih/color"
	"github.com/timae/ses/internal/db"
	"github.com/timae/ses/internal/pricing"
)

func StatsDashboard(s *db.Stats) {
	w := 42
	line := strings.Repeat("═", w)
	thin := strings.Repeat("─", w)

	fmt.Println("╔" + line + "╗")
	centerBox(w, "SESSION STATISTICS", true)
	fmt.Println("╠" + line + "╣")

	fieldBox(w, "Total sessions", fmt.Sprintf("%d", s.Total))
	fieldBox(w, "This week", fmt.Sprintf("%d", s.ThisWeek))
	fieldBox(w, "Median duration", formatDuration(s.MedianDurationSec))
	fieldBox(w, "Avg messages/session", fmt.Sprintf("%.0f", s.AvgMessages))
	fieldBox(w, "Total tool calls", fmt.Sprintf("%d", s.TotalToolCalls))

	// By source
	if len(s.BySource) > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "BY SOURCE", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		for _, e := range s.BySource {
			pct := 0
			if s.Total > 0 {
				pct = e.Count * 100 / s.Total
			}
			fieldBox(w, "  "+e.Name, fmt.Sprintf("%d  (%d%%)", e.Count, pct))
		}
	}

	// By model
	if len(s.ByModel) > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "BY MODEL", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		for _, e := range s.ByModel {
			fieldBox(w, "  "+e.Name, fmt.Sprintf("%d", e.Count))
		}
	}

	// Top projects
	if len(s.TopProjects) > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "TOP PROJECTS", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		for _, p := range s.TopProjects {
			name := shortenPath(p.Name)
			if len(name) > 30 {
				name = "..." + name[len(name)-27:]
			}
			fieldBox(w, "  "+name, fmt.Sprintf("%d", p.Count))
		}
	}

	// Activity heatmap
	if len(s.DailyActivity) > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "ACTIVITY (last 7 days)", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")

		maxCount := 0
		for _, d := range s.DailyActivity {
			if d.Count > maxCount {
				maxCount = d.Count
			}
		}

		barWidth := 12
		today := time.Now().Format("Mon")
		for _, d := range s.DailyActivity {
			filled := 0
			if maxCount > 0 {
				filled = d.Count * barWidth / maxCount
			}
			bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)

			marker := " "
			if d.Day == today {
				marker = "*"
			}

			content := fmt.Sprintf(" %s%s %s  %s  %-3d", marker, d.Day, d.Date, bar, d.Count)
			padded := padRightRunes(content, w)
			fmt.Fprintf(os.Stdout, "║%s║\n", padded)
		}
	}

	// Token usage. Never hide it silently: say why there is nothing to show.
	if s.Tokens.APICalls == 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "TOKENS", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		if s.TokenBackfillPending {
			fieldBox(w, "  Not indexed yet. Run:", "ses scan")
		} else {
			fieldBox(w, "  No token data for these sessions", "")
		}
	}
	if s.Tokens.APICalls > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "TOKENS", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		fieldBox(w, "  Input", formatTokens(s.Tokens.InputTokens))
		fieldBox(w, "  Output", formatTokens(s.Tokens.OutputTokens))
		fieldBox(w, "  Cache write", formatTokens(s.Tokens.CacheCreationTokens))
		fieldBox(w, "  Cache read", formatTokens(s.Tokens.CacheReadTokens))
		cacheable := s.Tokens.CacheReadTokens + s.Tokens.CacheCreationTokens
		if cacheable > 0 {
			hitPct := s.Tokens.CacheReadTokens * 100 / cacheable
			fieldBox(w, "  Cache hit rate", fmt.Sprintf("%d%%", hitPct))
		}
		total := s.Tokens.InputTokens + s.Tokens.OutputTokens +
			s.Tokens.CacheCreationTokens + s.Tokens.CacheReadTokens
		fieldBox(w, "  Total", formatTokens(total))
		fieldBox(w, "  API calls", fmt.Sprintf("%d", s.Tokens.APICalls))

		if len(s.TokensByModel) > 0 {
			var totalUSD float64
			var unpriced int64
			fmt.Println("║" + strings.Repeat(" ", w) + "║")
			fieldBox(w, "  By model", "in+out   ~API $")
			for _, m := range s.TokensByModel {
				name := m.Model
				if len(name) > 22 {
					name = name[:22]
				}
				usd, ok := pricing.Cost(m.Model, m.InputTokens, m.OutputTokens,
					m.CacheCreationTokens, m.CacheReadTokens)
				cost := "     -"
				if ok {
					totalUSD += usd
					cost = fmt.Sprintf("%6s", formatUSD(usd))
				} else {
					unpriced += m.InputTokens + m.OutputTokens + m.CacheCreationTokens + m.CacheReadTokens
				}
				fieldBox(w, "    "+name, fmt.Sprintf("%6s   %s", formatTokens(m.InputTokens+m.OutputTokens), cost))
			}
			fmt.Println("║" + strings.Repeat(" ", w) + "║")
			fieldBox(w, "  Est. API cost", formatUSD(totalUSD))
			if unpriced > 0 {
				fieldBox(w, "  (unpriced tokens)", formatTokens(unpriced))
			}
			fieldBox(w, "  list prices as of", pricing.AsOf)
		}
	}

	// Token usage per day (all tokens incl. cache, last 7 days)
	if len(s.TokensByDay) > 0 {
		byDay := make(map[string]int64, len(s.TokensByDay))
		var maxTok int64
		for _, d := range s.TokensByDay {
			t := d.InputTokens + d.OutputTokens + d.CacheCreationTokens + d.CacheReadTokens
			byDay[d.Day] = t
			if t > maxTok {
				maxTok = t
			}
		}
		fmt.Println("╠" + line + "╣")
		centerBox(w, "TOKENS (last 7 days)", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		barWidth := 12
		for i := 6; i >= 0; i-- {
			day := time.Now().AddDate(0, 0, -i)
			t := byDay[day.Format("2006-01-02")]
			filled := 0
			if maxTok > 0 {
				filled = int(t * int64(barWidth) / maxTok)
			}
			bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
			marker := " "
			if i == 0 {
				marker = "*"
			}
			content := fmt.Sprintf(" %s%s %s  %s  %s",
				marker, day.Format("Mon"), day.Format("01/02"), bar, formatTokens(t))
			fmt.Fprintf(os.Stdout, "║%s║\n", padRightRunes(content, w))
		}
	}

	// Top tags
	if len(s.TopTags) > 0 {
		fmt.Println("╠" + line + "╣")
		centerBox(w, "TOP TAGS", false)
		fmt.Println("║" + strings.Repeat(" ", w) + "║")
		var tagStrs []string
		for _, t := range s.TopTags {
			tagStrs = append(tagStrs, fmt.Sprintf("#%s (%d)", t.Name, t.Count))
		}
		tagLine := strings.Join(tagStrs, "  ")
		if len(tagLine) > w-4 {
			tagLine = tagLine[:w-7] + "..."
		}
		padded := padRight("  "+tagLine, w)
		fmt.Fprintf(os.Stdout, "║%s║\n", padded)
	}

	_ = thin
	fmt.Println("╚" + strings.Repeat("═", w) + "╝")
}

func centerBox(w int, text string, isBold bool) {
	pad := (w - len(text)) / 2
	if pad < 0 {
		pad = 0
	}
	line := strings.Repeat(" ", pad) + text + strings.Repeat(" ", w-pad-len(text))
	if isBold {
		fmt.Fprintf(os.Stdout, "║%s║\n", color.New(color.Bold).Sprint(line))
	} else {
		fmt.Fprintf(os.Stdout, "║%s║\n", line)
	}
}

func fieldBox(w int, label, value string) {
	gap := w - len(label) - len(value) - 2
	if gap < 1 {
		gap = 1
	}
	line := " " + label + strings.Repeat(" ", gap) + value + " "
	if len(line) < w {
		line += strings.Repeat(" ", w-len(line))
	}
	if len(line) > w {
		line = line[:w]
	}
	fmt.Fprintf(os.Stdout, "║%s║\n", line)
}

func padRight(s string, w int) string {
	if len(s) >= w {
		return s[:w]
	}
	return s + strings.Repeat(" ", w-len(s))
}

func padRightRunes(s string, w int) string {
	runeCount := utf8.RuneCountInString(s)
	if runeCount >= w {
		// Truncate by runes
		runes := []rune(s)
		return string(runes[:w])
	}
	return s + strings.Repeat(" ", w-runeCount)
}

func formatTokens(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%d", n)
}

func formatUSD(v float64) string {
	switch {
	case v >= 10_000:
		return fmt.Sprintf("$%.1fk", v/1000)
	case v >= 100:
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func formatDuration(seconds float64) string {
	d := time.Duration(seconds) * time.Second
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}
