package scanner

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/timae/ses/internal/model"
)

type CodexScanner struct {
	Home       string // ~/.codex
	historyMap map[string]codexHistoryEntry
}

func NewCodexScanner(home string) *CodexScanner {
	return &CodexScanner{
		Home:       home,
		historyMap: make(map[string]codexHistoryEntry),
	}
}

var _ Scanner = (*CodexScanner)(nil)

type codexHistoryEntry struct {
	SessionID string `json:"session_id"`
	Ts        int64  `json:"ts"`
	Text      string `json:"text"`
}

type codexTranscriptLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"` // "session_meta", "event_msg", "response_item", "turn_context"
	Payload   json.RawMessage `json:"payload"`
}

type codexSessionMeta struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	CWD       string `json:"cwd"`
	Git       struct {
		Branch     string `json:"branch"`
		CommitHash string `json:"commit_hash"`
	} `json:"git"`
	ModelProvider string `json:"model_provider"`
	CLIVersion    string `json:"cli_version"`
}

type codexEventPayload struct {
	Type    string `json:"type"` // "task_started", "user_message", "agent_message", "token_count", "task_complete"
	Message string `json:"message"`
	Phase   string `json:"phase"`
}

// codexTokenUsage is OpenAI-style usage: input_tokens INCLUDES cached and
// cache-write input, unlike Claude where the three are disjoint.
type codexTokenUsage struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

// toClaude maps to the index's disjoint input/cache_write/cache_read split.
func (u codexTokenUsage) toClaude() *claudeUsage {
	fresh := u.InputTokens - u.CachedInputTokens - u.CacheWriteInputTokens
	if fresh < 0 {
		fresh = 0
	}
	return &claudeUsage{
		InputTokens:              fresh,
		CacheCreationInputTokens: u.CacheWriteInputTokens,
		CacheReadInputTokens:     u.CachedInputTokens,
		OutputTokens:             u.OutputTokens,
	}
}

// token_usage_record: one per model response, with an id to dedup on.
type codexUsageRecord struct {
	Model      string          `json:"model"`
	ResponseID string          `json:"response_id"`
	Usage      codexTokenUsage `json:"usage"`
}

// event_msg/token_count: older format; last_token_usage is the latest
// response, total_token_usage the running session total.
type codexTokenCount struct {
	Info *struct {
		Total codexTokenUsage `json:"total_token_usage"`
		Last  codexTokenUsage `json:"last_token_usage"`
	} `json:"info"`
}

type codexResponseItem struct {
	Type      string `json:"type"` // "message", "function_call", "function_call_output", "reasoning"
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Role      string `json:"role"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func (s *CodexScanner) Discover() ([]SessionFile, error) {
	// Read history
	histFile := filepath.Join(s.Home, "history.jsonl")
	if f, err := os.Open(histFile); err == nil {
		sc := NewLineScanner(f)
		for sc.Scan() {
			var e codexHistoryEntry
			if json.Unmarshal(sc.Bytes(), &e) == nil && e.SessionID != "" {
				s.historyMap[e.SessionID] = e
			}
		}
		f.Close()
	}

	// Find transcript files
	pattern := filepath.Join(s.Home, "sessions", "*", "*", "*", "*.jsonl")
	transcripts, _ := filepath.Glob(pattern)

	var files []SessionFile
	for _, tp := range transcripts {
		base := filepath.Base(tp)
		// rollout-{timestamp}-{sessionId}.jsonl
		sessionID := ExtractCodexSessionID(base)
		if sessionID == "" {
			continue
		}

		info, err := os.Stat(tp)
		if err != nil {
			continue
		}

		files = append(files, SessionFile{
			TranscriptPath: tp,
			SourceType:     model.SourceCodex,
			SourceID:       sessionID,
			Mtime:          info.ModTime().Unix(),
			Size:           info.Size(),
		})
	}

	return files, nil
}

func (s *CodexScanner) Parse(sf SessionFile) (*model.Session, []model.Message, error) {
	f, err := os.Open(sf.TranscriptPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	session := &model.Session{
		ShortID:         ShortID(model.SourceCodex, sf.SourceID),
		SourceType:      model.SourceCodex,
		SourceID:        sf.SourceID,
		TranscriptPath:  sf.TranscriptPath,
		TranscriptMtime: time.Unix(sf.Mtime, 0),
		TranscriptSize:  sf.Size,
	}

	// Apply first prompt from history
	if hist, ok := s.historyMap[sf.SourceID]; ok {
		session.FirstPrompt = hist.Text
		session.StartedAt = time.Unix(hist.Ts, 0)
	}

	var messages []model.Message
	filesMap := make(map[string]string)

	// Newer transcripts carry both token_usage_record and token_count for the
	// same responses; count records when present, else fall back to counts.
	recUsage := newUsageAccumulator()
	cntUsage := newUsageAccumulator()
	var lastCountTotal int64
	currentModel := ""
	dayOf := func(ts string) string {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			return t.Local().Format("2006-01-02")
		}
		if !session.StartedAt.IsZero() {
			return session.StartedAt.Local().Format("2006-01-02")
		}
		return ""
	}

	sc := NewLineScanner(f)

	for sc.Scan() {
		var line codexTranscriptLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}

		// Track timestamp for EndedAt
		if line.Timestamp != "" {
			if t, err := time.Parse(time.RFC3339Nano, line.Timestamp); err == nil {
				if session.StartedAt.IsZero() {
					session.StartedAt = t
				}
				session.EndedAt = t
			}
		}

		switch line.Type {
		case "turn_context":
			var tc struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(line.Payload, &tc) == nil && tc.Model != "" {
				currentModel = tc.Model
				session.Model = tc.Model
			}

		case "token_usage_record":
			var rec codexUsageRecord
			if json.Unmarshal(line.Payload, &rec) == nil {
				m := rec.Model
				if m == "" {
					m = currentModel
				}
				recUsage.Add(rec.ResponseID, m, dayOf(line.Timestamp), rec.Usage.toClaude())
			}

		case "session_meta":
			var meta codexSessionMeta
			if json.Unmarshal(line.Payload, &meta) == nil {
				session.CWD = meta.CWD
				session.Project = meta.CWD
				session.GitBranch = meta.Git.Branch
				session.GitCommit = meta.Git.CommitHash
				if session.Model == "" {
					session.Model = meta.ModelProvider
				}
				if meta.Timestamp != "" {
					if t, err := time.Parse(time.RFC3339Nano, meta.Timestamp); err == nil {
						session.StartedAt = t
					}
				}
			}

		case "event_msg":
			var evt codexEventPayload
			if json.Unmarshal(line.Payload, &evt) != nil {
				continue
			}
			switch evt.Type {
			case "token_count":
				var tcnt codexTokenCount
				if json.Unmarshal(line.Payload, &tcnt) == nil && tcnt.Info != nil &&
					tcnt.Info.Total.TotalTokens != lastCountTotal {
					lastCountTotal = tcnt.Info.Total.TotalTokens
					cntUsage.Add("", currentModel, dayOf(line.Timestamp), tcnt.Info.Last.toClaude())
				}
			case "user_message":
				if evt.Message != "" {
					session.MessageCount++
					session.UserPrompts = append(session.UserPrompts, evt.Message)
					messages = append(messages, model.Message{
						Role:    "user",
						Content: evt.Message,
					})
					if session.FirstPrompt == "" {
						session.FirstPrompt = evt.Message
					}
				}
			case "agent_message":
				if evt.Message != "" {
					session.MessageCount++
					session.LastAssistant = evt.Message
					messages = append(messages, model.Message{
						Role:    "assistant",
						Content: evt.Message,
					})
				}
			}

		case "response_item":
			var item codexResponseItem
			if json.Unmarshal(line.Payload, &item) != nil {
				continue
			}
			if item.Type == "function_call" {
				session.ToolCallCount++
				tc := model.Message{
					Role:     "tool_use",
					ToolName: item.Name,
				}
				// Try to extract file paths from arguments
				if item.Name == "exec_command" {
					var args struct {
						Cmd string `json:"cmd"`
					}
					if json.Unmarshal([]byte(item.Arguments), &args) == nil {
						tc.Content = args.Cmd
					}
				}
				messages = append(messages, tc)
			}
		}
	}

	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("reading transcript: %w", err)
	}

	if session.CWD == "" {
		session.CWD = session.Project
	}

	if recUsage.apiCalls > 0 {
		recUsage.ApplyTo(session)
	} else {
		cntUsage.ApplyTo(session)
	}

	for path, action := range filesMap {
		session.Files = append(session.Files, model.SessionFile{
			FilePath: path,
			Action:   action,
		})
	}

	return session, messages, nil
}

func ExtractCodexSessionID(filename string) string {
	// rollout-2026-03-21T14:50:05.240Z-019d10df-c30d-7f41-8c2e-fb61ecc0271d.jsonl
	name := strings.TrimSuffix(filename, ".jsonl")
	if !strings.HasPrefix(name, "rollout-") {
		return ""
	}
	// Find the UUID: 8-4-4-4-12 pattern after the ISO timestamp
	// Format: rollout-{ISO}-{UUID}
	// The UUID starts after the ISO timestamp which contains 'Z-'
	parts := strings.SplitN(name, "Z-", 2)
	if len(parts) < 2 {
		// Try without Z
		parts = strings.SplitN(name, "-", 2)
		if len(parts) < 2 {
			return ""
		}
		return parts[1]
	}
	return parts[1]
}
