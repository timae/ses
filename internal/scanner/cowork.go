package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/timae/ses/internal/model"
)

// CoworkScanner indexes Cowork sessions from the Claude desktop app.
//
// Layout under Root (~/Library/Application Support/Claude/local-agent-mode-sessions):
//
//	<account>/<org>/<session>.json                                  session metadata
//	<account>/<org>/<session>/.claude/projects/<dir>/<uuid>.jsonl   transcript
//
// Transcripts are Claude Code format, so parsing (incl. token usage) is
// delegated to ClaudeScanner; the metadata supplies the project folder,
// since the in-VM cwd (/sessions/<name>) means nothing on the host.
//
// Chat-tab conversations are server-side only and are not visible here; the
// desktop app's Code tab writes to ~/.claude and is already indexed as claude.
type CoworkScanner struct {
	Root   string
	claude *ClaudeScanner
	meta   map[string]coworkMeta // session dir -> metadata
}

type coworkMeta struct {
	CLISessionID        string   `json:"cliSessionId"`
	Title               string   `json:"title"`
	Model               string   `json:"model"`
	UserSelectedFolders []string `json:"userSelectedFolders"`
}

func NewCoworkScanner(root string) *CoworkScanner {
	c := NewClaudeScanner(root)
	c.Source = model.SourceCowork
	return &CoworkScanner{Root: root, claude: c, meta: make(map[string]coworkMeta)}
}

var _ Scanner = (*CoworkScanner)(nil)

func (s *CoworkScanner) Discover() ([]SessionFile, error) {
	s.meta = make(map[string]coworkMeta)
	metaFiles, _ := filepath.Glob(filepath.Join(s.Root, "*", "*", "*.json"))
	for _, f := range metaFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var m coworkMeta
		if json.Unmarshal(data, &m) == nil && m.CLISessionID != "" {
			s.meta[strings.TrimSuffix(f, ".json")] = m
		}
	}

	transcripts, _ := filepath.Glob(filepath.Join(s.Root, "*", "*", "*", ".claude", "projects", "*", "*.jsonl"))
	var files []SessionFile
	for _, tp := range transcripts {
		info, err := os.Stat(tp)
		if err != nil {
			continue
		}
		files = append(files, SessionFile{
			TranscriptPath: tp,
			SourceType:     model.SourceCowork,
			SourceID:       strings.TrimSuffix(filepath.Base(tp), ".jsonl"),
			Mtime:          info.ModTime().Unix(),
			Size:           info.Size(),
		})
	}
	return files, nil
}

func (s *CoworkScanner) Parse(sf SessionFile) (*model.Session, []model.Message, error) {
	session, messages, err := s.claude.Parse(sf)
	if err != nil {
		return nil, nil, err
	}

	// <session>/.claude/projects/<dir>/<uuid>.jsonl -> <session>
	sessionDir := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(sf.TranscriptPath))))
	meta, ok := s.meta[sessionDir]

	session.Project = "cowork"
	session.CWD = ""
	if ok {
		if len(meta.UserSelectedFolders) > 0 {
			session.Project = meta.UserSelectedFolders[0]
			session.CWD = meta.UserSelectedFolders[0]
		}
		if session.Model == "" {
			session.Model = meta.Model
		}
		if meta.Title != "" && session.FirstPrompt == "" {
			session.FirstPrompt = meta.Title
		}
	}
	return session, messages, nil
}
