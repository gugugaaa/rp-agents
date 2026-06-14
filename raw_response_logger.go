package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type RawResponseLogger struct {
	mu  sync.Mutex
	dir string
	seq int
}

func OpenRawResponseLogger(dir string) (*RawResponseLogger, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	return &RawResponseLogger{dir: dir}, nil
}

func (l *RawResponseLogger) Save(agent *Agent, phase, taskID, model, raw string) {
	if l == nil || agent == nil {
		return
	}
	l.mu.Lock()
	l.seq++
	seq := l.seq
	l.mu.Unlock()

	name := fmt.Sprintf("%04d_%s_%s_%s_%s.md",
		seq,
		safeFilename(phase),
		safeFilename(agent.ID+"-"+agent.Name),
		safeFilename(firstNonEmpty(taskID, "no-task")),
		safeFilename(model),
	)
	path := filepath.Join(l.dir, name)
	body := fmt.Sprintf("# LLM response\n\nagent: %s\nagent_id: %s\nphase: %s\ntask_id: %s\nmodel: %s\nsaved_at: %s\nchars: %d\n\n```text\n%s\n```\n",
		agent.Name,
		agent.ID,
		phase,
		taskID,
		model,
		time.Now().Format(time.RFC3339Nano),
		len([]rune(raw)),
		raw,
	)
	_ = os.WriteFile(path, []byte(body), 0644)
}

func safeFilename(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "empty"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "empty"
	}
	if len(out) > 80 {
		return out[:80]
	}
	return out
}
