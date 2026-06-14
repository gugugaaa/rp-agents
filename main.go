package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type tickMsg time.Time

type model struct {
	rt          *Runtime
	width       int
	height      int
	logPath     string
	timeline    string
	saveError   string
	paused      bool
	showPrivate bool
	debug       bool
	interval    time.Duration
}

func main() {
	run := flag.Bool("run", false, "run the async scheduler preview and print the result")
	duration := flag.Duration("duration", 30*time.Second, "duration for --run")
	scenePath := flag.String("scene", "scene_jpm.xml", "scene XML path")
	envPath := flag.String("env", ".env", "env file path")
	logPath := flag.String("log", "logs/run.jsonl", "save structured JSONL runtime events to this path")
	timelinePath := flag.String("timeline", "logs/run.timeline.md", "save human-readable timeline to this path")
	rawResponseDir := flag.String("raw-responses", "logs/each-llm-response-do-not-open-to-save-tokens", "save each raw LLM response to searchable files")
	debug := flag.Bool("debug", false, "show developer log paths and internal status")
	web := flag.Bool("web", false, "serve the native HTML viewer")
	addr := flag.String("addr", "127.0.0.1:8787", "address for --web")
	flag.Parse()

	scene, err := LoadScene(*scenePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg, err := LoadConfig(*envPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	runLogger, err := OpenRunLogger(*logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer runLogger.Close()
	timelineLogger, err := OpenTimelineLogger(*timelinePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer timelineLogger.Close()
	rawResponseLogger, err := OpenRawResponseLogger(*rawResponseDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	client := NewDeepSeekClient(cfg).WithLogger(runLogger)
	rt := NewRuntime(scene, cfg, client, runLogger).WithTimeline(timelineLogger).WithRawResponses(rawResponseLogger)

	if *run {
		rt.RunPump(*duration, 120*time.Millisecond)
		if err := timelineLogger.Close(); err == nil {
			if raw, readErr := os.ReadFile(*timelinePath); readErr == nil {
				fmt.Print(string(raw))
				return
			}
		}
		fmt.Print(renderTimelineSnapshot(rt))
		return
	}

	if *web {
		if err := serveWebViewer(*addr, rt, *debug); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if _, err := tea.NewProgram(model{
		rt:          rt,
		logPath:     *logPath,
		timeline:    *timelinePath,
		showPrivate: true,
		debug:       *debug,
		interval:    120 * time.Millisecond,
	}).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (m model) Init() tea.Cmd {
	return frameTick(m.interval)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c", "s":
			return m, tea.Quit
		case " ", "enter":
			m.paused = !m.paused
		case "p":
			m.showPrivate = !m.showPrivate
		case "+", "=":
			m.interval = speedUp(m.interval)
		case "-", "_":
			m.interval = slowDown(m.interval)
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tickMsg:
		cmds := []tea.Cmd{frameTick(m.interval)}
		if !m.paused {
			m.rt.Pump(time.Time(msg))
		}
		return m, tea.Batch(cmds...)
	}
	return m, nil
}

func frameTick(interval time.Duration) tea.Cmd {
	if interval <= 0 {
		interval = 120 * time.Millisecond
	}
	return tea.Tick(interval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func speedUp(interval time.Duration) time.Duration {
	next := interval / 2
	if next < 30*time.Millisecond {
		return 30 * time.Millisecond
	}
	return next
}

func slowDown(interval time.Duration) time.Duration {
	next := interval * 2
	if next > 960*time.Millisecond {
		return 960 * time.Millisecond
	}
	return next
}

func renderTasks(rt *Runtime) string {
	if len(rt.Scene.Tasks) == 0 {
		return "Tasks: empty, memory-driven free chat mode"
	}
	label := "Tasks"
	if rt.Scene.TaskPolicy == TaskPolicyLoose {
		label = "Concerns"
	}
	parts := make([]string, 0, len(rt.Scene.Tasks))
	for _, task := range rt.Scene.Tasks {
		mark := "[ ]"
		if task.Complete {
			mark = "[x]"
		} else if task.Shifted {
			mark = "[>]"
		}
		parts = append(parts, fmt.Sprintf("%s %s", mark, task.ID))
	}
	return label + ": " + strings.Join(parts, "  ")
}

func renderAgentStrip(rt *Runtime, width int) string {
	lines := []string{}
	for _, agent := range rt.Scene.Agents {
		stateText := "在听"
		if state, ok := rt.AgentStates[agent.ID]; ok {
			stateText = publicAgentMode(state.Mode)
		}
		mod := " "
		if agent.Moderator {
			mod = "*"
		}
		thought, ok := rt.Thoughts[agent.ID]
		summary := "还在观察"
		if !ok {
			lines = append(lines, fmt.Sprintf("%s%-6s %-15s %s", mod, agent.Name, stateText, summary))
			continue
		}
		summary = thought.Summary
		if thought.Error != "" {
			summary = "一时走神"
		}
		line := fmt.Sprintf("%s%-6s %-15s %s", mod, agent.Name, stateText, truncate(summary, 34))
		lines = append(lines, fitLine(line, width))
	}
	return strings.Join(lines, "\n")
}

func publicAgentMode(mode AgentMode) string {
	switch mode {
	case AgentThinking:
		return "在想"
	case AgentSpeakGate, AgentAwaitingArbiter:
		return "要说"
	case AgentCooldown:
		return "缓一缓"
	case AgentError:
		return "走神"
	default:
		return "在听"
	}
}

func renderScreen(m model) string {
	rt := m.rt
	width := m.width
	height := m.height
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 30
	}
	agentLines := strings.Split(renderAgentStrip(rt, width), "\n")
	privateLines := []string{}
	if m.showPrivate {
		privateLines = strings.Split(renderPrivateEvents(rt, width, 4), "\n")
	}
	publicHeight := height - len(agentLines) - len(privateLines) - 10
	if publicHeight < 6 {
		publicHeight = 6
	}

	var b strings.Builder
	fmt.Fprintln(&b, fitLine(rt.Scene.Title+" / "+rt.Scene.Topic, width))
	fmt.Fprintln(&b, fitLine(renderTasks(rt), width))
	fmt.Fprintln(&b, fitLine(renderStatus(m), width))
	fmt.Fprintf(&b, "\n%s\n", firstNonEmptyStr(rt.Scene.Prompts.PublicLabel, "大厅"))
	b.WriteString(renderLog(rt, width, publicHeight))
	if m.showPrivate {
		fmt.Fprintf(&b, "\n%s\n", firstNonEmptyStr(rt.Scene.Prompts.PrivateLabel, "各人心里"))
		b.WriteString(strings.Join(privateLines, "\n"))
		if len(privateLines) > 0 {
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\n%s\n", "角色")
	b.WriteString(strings.Join(agentLines, "\n"))
	if rt.Done {
		tw := defaultTaskWord(rt.Scene)
		fmt.Fprintf(&b, "\n\n所有%s已完成。", tw)
	}
	return b.String()
}

func renderStatus(m model) string {
	state := "运行中"
	if m.paused {
		state = "已暂停"
	}
	private := "心声开"
	if !m.showPrivate {
		private = "心声关"
	}
	return fmt.Sprintf("%s · 速度 %s · %s", state, speedLabel(m.interval), private)
}

func speedLabel(interval time.Duration) string {
	switch {
	case interval <= 30*time.Millisecond:
		return "4x"
	case interval <= 60*time.Millisecond:
		return "2x"
	case interval <= 120*time.Millisecond:
		return "1x"
	case interval <= 240*time.Millisecond:
		return "0.5x"
	default:
		return "0.25x"
	}
}

func (m model) View() string {
	screen := renderScreen(m)
	if m.height <= 0 {
		return screen
	}
	lines := strings.Split(screen, "\n")
	if len(lines) > m.height-1 {
		lines = lines[:m.height-1]
	}
	footer := "space pause/resume · +/- speed · p inner voices · s stop · q quit"
	if m.debug && m.logPath != "" {
		footer += " · jsonl " + m.logPath
	}
	if m.debug && m.timeline != "" {
		footer += " · timeline " + m.timeline
	}
	if m.saveError != "" {
		footer += " · save error: " + m.saveError
	}
	return strings.Join(lines, "\n") + "\n" + footer
}

func renderPrivateEvents(rt *Runtime, width int, maxItems int) string {
	if len(rt.PrivateEvents) == 0 {
		return "还没有明显的私下反应"
	}
	start := len(rt.PrivateEvents) - maxItems
	if start < 0 {
		start = 0
	}
	lines := []string{}
	for _, evt := range rt.PrivateEvents[start:] {
		prefix := fmt.Sprintf("%02d %-6s ", evt.Tick, evt.Agent)
		lines = append(lines, wrapLine(prefix+evt.Text, width, strings.Repeat(" ", len([]rune(prefix))))...)
	}
	return strings.Join(lines, "\n")
}

func renderLog(rt *Runtime, width int, maxLines int) string {
	events := rt.Log
	lines := []string{}
	for _, event := range events {
		prefix := fmt.Sprintf("%02d %-6s ", event.ID, event.Speaker)
		lines = append(lines, wrapLine(prefix+event.Text, width, strings.Repeat(" ", len([]rune(prefix))))...)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderPlain(rt *Runtime) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", rt.Scene.Title)
	fmt.Fprintf(&b, "%s\n\n", renderTasksPlain(rt))
	b.WriteString("## Public Log\n")
	b.WriteString(renderLog(rt, 100, 0))
	b.WriteString("\n## Agent Memories\n")
	for _, agent := range rt.Scene.Agents {
		fmt.Fprintf(&b, "- %s (%s): %d memories\n", agent.Name, agent.Role, len(agent.Memories))
		for _, mem := range agent.Memories {
			fmt.Fprintf(&b, "  - [%s %.2f %s] %s\n", mem.Source, mem.Salience, strings.Join(mem.Topics, ","), mem.Text)
		}
	}
	if len(rt.PrivateEvents) > 0 {
		fmt.Fprintf(&b, "\n## %s\n", firstNonEmptyStr(rt.Scene.Prompts.PrivateLabel, "私人看板"))
		for _, evt := range rt.PrivateEvents {
			fmt.Fprintf(&b, "- %02d %s [%s]: %s\n", evt.Tick, evt.Agent, evt.ActionType, evt.Text)
		}
	}
	b.WriteString("\n## Private Thought Summaries\n")
	b.WriteString(renderAgentStrip(rt, 100))
	b.WriteString("\n")
	b.WriteString("\n## Trace\n")
	b.WriteString(renderTrace(rt, 80))
	return b.String()
}

func renderTrace(rt *Runtime, limit int) string {
	if len(rt.Trace) == 0 {
		return "(empty)\n"
	}
	start := 0
	if len(rt.Trace) > limit {
		start = len(rt.Trace) - limit
	}
	return strings.Join(rt.Trace[start:], "\n") + "\n"
}

func wrapLine(line string, width int, indent string) []string {
	if width <= 20 {
		return []string{line}
	}
	runes := []rune(line)
	if len(runes) <= width {
		return []string{line}
	}
	var out []string
	firstWidth := width
	nextWidth := width - len([]rune(indent))
	if nextWidth < 20 {
		nextWidth = width
		indent = ""
	}
	for len(runes) > 0 {
		chunkWidth := firstWidth
		prefix := ""
		if len(out) > 0 {
			chunkWidth = nextWidth
			prefix = indent
		}
		if len(runes) <= chunkWidth {
			out = append(out, prefix+string(runes))
			break
		}
		cut := chunkWidth
		for cut > chunkWidth/2 && runes[cut-1] != ' ' && runes[cut-1] != '，' && runes[cut-1] != '。' {
			cut--
		}
		if cut <= chunkWidth/2 {
			cut = chunkWidth
		}
		out = append(out, prefix+strings.TrimSpace(string(runes[:cut])))
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	return out
}

func fitLine(line string, width int) string {
	if width <= 0 {
		return line
	}
	runes := []rune(line)
	if len(runes) <= width {
		return line
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func renderTasksPlain(rt *Runtime) string {
	if len(rt.Scene.Tasks) == 0 {
		return "Tasks: empty"
	}
	label := "Tasks"
	if rt.Scene.TaskPolicy == TaskPolicyLoose {
		label = "Concerns"
	}
	parts := make([]string, 0, len(rt.Scene.Tasks))
	for _, task := range rt.Scene.Tasks {
		mark := " "
		if task.Complete {
			mark = "x"
		} else if task.Shifted {
			mark = ">"
		}
		parts = append(parts, fmt.Sprintf("[%s] %s", mark, task.ID))
	}
	return label + ": " + strings.Join(parts, " ")
}
