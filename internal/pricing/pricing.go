// Package pricing estimates what token usage would cost at Anthropic
// first-party API list prices. On subscription seats nothing is billed per
// token; the figure is an "API-equivalent" yardstick for comparing models
// and spotting expensive sessions, not an invoice.
package pricing

import (
	"regexp"
	"strings"
)

// AsOf is the date the table below was taken from Anthropic's published
// prices. Update both together.
const AsOf = "2026-11-03"

// Rate is USD per million tokens.
type Rate struct {
	Input, Output, CacheRead float64
}

// Cache writes are priced as a multiple of Input: 1.25x for the 5-minute
// TTL, 2x for the 1-hour TTL. Transcripts don't keep the split in the index
// and Claude Code writes 1-hour entries, so the estimate uses 2x.
const cacheWriteMultiplier = 2.0

var rates = map[string]Rate{
	"claude-fable-5-2":  {8, 40, 0.20},
	"claude-mythos-5-2": {8, 40, 0.20},
	"claude-fable-5-1":  {10, 50, 0.25},
	"claude-mythos-5-1": {10, 50, 0.25},
	"claude-fable-5":    {10, 50, 1.00},
	"claude-mythos-5":   {10, 50, 1.00},
	"claude-opus-5-5":   {4, 20, 0.20},
	"claude-opus-5":     {5, 25, 0.50},
	"claude-opus-4-8":   {5, 25, 0.50},
	"claude-opus-4-7":   {5, 25, 0.50},
	"claude-opus-4-6":   {5, 25, 0.50},
	"claude-sonnet-5-5": {2, 10, 0.10},
	"claude-sonnet-5":   {2, 10, 0.20},
	"claude-sonnet-4-6": {3, 15, 0.30},
	"claude-haiku-5-5":  {0.10, 0.50, 0.01}, // prompts <=100K; long-prompt tier not modelled
	"claude-haiku-4-5":  {1, 5, 0.10},
}

var (
	bracketSuffix = regexp.MustCompile(`\[[^\]]*\]$`) // "claude-fable-5[1m]"
	dateSuffix    = regexp.MustCompile(`-\d{8}$`)     // "claude-haiku-4-5-20251001"
)

// Normalize maps a model id as written in transcripts to a table key.
func Normalize(model string) string {
	m := strings.TrimSpace(strings.ToLower(model))
	m = bracketSuffix.ReplaceAllString(m, "")
	m = dateSuffix.ReplaceAllString(m, "")
	m = strings.TrimPrefix(m, "anthropic.")
	return m
}

// Lookup returns the rate for a model and whether it is known.
func Lookup(model string) (Rate, bool) {
	r, ok := rates[Normalize(model)]
	return r, ok
}

// Cost returns the estimated USD cost and whether the model was priced.
// cacheWrite and cacheRead are disjoint from input, as in Claude usage.
func Cost(model string, input, output, cacheWrite, cacheRead int64) (float64, bool) {
	r, ok := Lookup(model)
	if !ok {
		return 0, false
	}
	usd := float64(input)*r.Input +
		float64(output)*r.Output +
		float64(cacheWrite)*r.Input*cacheWriteMultiplier +
		float64(cacheRead)*r.CacheRead
	return usd / 1e6, true
}
