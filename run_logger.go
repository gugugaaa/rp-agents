package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type RunLogger struct {
	mu   sync.Mutex
	file *os.File
}

type TimelineLogger struct {
	mu      sync.Mutex
	file    *os.File
	started time.Time
}

func OpenRunLogger(path string) (*RunLogger, error) {
	if path == "" {
		return nil, nil
	}
	if err := ensureLogDir(path); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, err
	}
	return &RunLogger{file: file}, nil
}

func OpenTimelineLogger(path string) (*TimelineLogger, error) {
	if path == "" {
		return nil, nil
	}
	if err := ensureLogDir(path); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, err
	}
	logger := &TimelineLogger{file: file, started: time.Now()}
	_, _ = file.WriteString("# timeline\n\n")
	return logger, nil
}

func ensureLogDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}
	return os.MkdirAll(dir, 0755)
}

func (l *RunLogger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	return l.file.Close()
}

func (l *TimelineLogger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	return l.file.Close()
}

func (l *RunLogger) Event(event string, fields map[string]any) {
	if l == nil || l.file == nil {
		return
	}
	if !keepRunLogEvent(event) {
		return
	}
	row := map[string]any{
		"event": event,
	}
	for _, key := range runLogKeys(event) {
		if value, ok := fields[key]; ok {
			row[key] = value
		}
	}

	raw, err := json.Marshal(row)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.file.Write(append(raw, '\n'))
}

func keepRunLogEvent(event string) bool {
	switch event {
	case "runtime.init",
		"llm.request_done",
		"llm.request_error",
		"agent.floor_yielded",
		"agent.private_action",
		"agent.think_done",
		"agent.speak_gate_done",
		"arbiter.chosen",
		"task.completed",
		"reaction_window.opened",
		"reaction_window.silence",
		"reaction_window.turn_used",
		"reaction_window.closed":
		return true
	default:
		return false
	}
}

func runLogKeys(event string) []string {
	common := []string{"agent", "role", "model", "duration_ms", "reason", "error"}
	switch {
	case event == "runtime.init":
		return []string{"scene", "agents", "tasks", "fast_model", "smart_model", "think_interval_ms", "max_concurrent_thinks", "speaker_cooldown_ms"}
	case strings.HasPrefix(event, "llm."):
		return []string{"model", "stream", "duration_ms", "chars", "error", "status", "request_bytes", "system_chars", "user_chars", "max_tokens", "event_count", "choice_count", "delta_count", "empty_delta_count", "reasoning_count", "first_event_ms", "first_choice_ms", "first_delta_ms", "last_delta_ms"}
	case event == "agent.think_done":
		return append(common, "task_id", "should_react", "urgency")
	case event == "agent.private_action":
		return append(common, "task_id", "action_type", "chars")
	case event == "agent.floor_yielded":
		return append(common, "task_id")
	case event == "agent.speak_gate_done":
		return append(common, "should_speak", "kind", "priority", "task_id", "task_status", "complete_task", "reaction", "max_turns", "stay_on_task", "chars")
	case event == "arbiter.chosen":
		return []string{"agent", "kind", "priority", "task_id", "reason", "task_status", "complete_task", "candidates", "source", "stay_on_task"}
	case event == "task.completed":
		return []string{"task_id", "agent", "reason", "source", "task_status"}
	case strings.HasPrefix(event, "reaction_window."):
		return []string{"task_id", "owner", "target_role", "max_turns", "used_turns", "max_silence", "silence_count", "agent", "reason"}
	default:
		return common
	}
}

func (l *TimelineLogger) Line(format string, args ...any) {
	if l == nil || l.file == nil {
		return
	}
	text := fmt.Sprintf(format, args...)
	l.write("%06.1fs  %s\n", time.Since(l.started).Seconds(), text)
}

func (l *TimelineLogger) Block(header string, body string) {
	if l == nil || l.file == nil {
		return
	}
	if body == "" {
		body = "(empty)"
	}
	l.write("%06.1fs  %s\n%s\n\n", time.Since(l.started).Seconds(), header, body)
}

func (l *TimelineLogger) write(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = fmt.Fprintf(l.file, format, args...)
}
