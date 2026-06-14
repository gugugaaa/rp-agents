package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeModel struct{}

func (fakeModel) Complete(_ context.Context, req ModelRequest) (string, error) {
	return fakeComplete(req)
}

type blockingThinkModel struct {
	release chan struct{}
}

func (m blockingThinkModel) Complete(_ context.Context, req ModelRequest) (string, error) {
	if strings.Contains(req.System, "私有思考模型") {
		<-m.release
	}
	return fakeComplete(req)
}

func (m blockingThinkModel) CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	out, err := m.Complete(ctx, req)
	if err == nil && onDelta != nil {
		onDelta(out)
	}
	return out, err
}

type blockingSpeakModel struct {
	release chan struct{}
	entered chan struct{}
}

func (m blockingSpeakModel) Complete(_ context.Context, req ModelRequest) (string, error) {
	if strings.Contains(req.System, "角色发言模型") {
		if m.entered != nil {
			select {
			case m.entered <- struct{}{}:
			default:
			}
		}
		<-m.release
	}
	return fakeComplete(req)
}

func (m blockingSpeakModel) CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	out, err := m.Complete(ctx, req)
	if err == nil && onDelta != nil {
		onDelta(out)
	}
	return out, err
}

type staySpeakModel struct{}

func (staySpeakModel) Complete(_ context.Context, req ModelRequest) (string, error) {
	if strings.Contains(req.System, "角色发言模型") && strings.Contains(req.User, "角色：林老师") {
		return "CTRL {\"action\":\"speak\",\"reason\":\"继续停留\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0},\"stay_on_task\":true}\nTEXT\n这里再停一下，把这个点拆开讲。", nil
	}
	return fakeComplete(req)
}

func (m staySpeakModel) CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	out, err := m.Complete(ctx, req)
	if err == nil && onDelta != nil {
		onDelta(out)
	}
	return out, err
}

type repeatedModeratorLineModel struct {
	line string
}

func (m repeatedModeratorLineModel) Complete(_ context.Context, req ModelRequest) (string, error) {
	if strings.Contains(req.System, "角色发言模型") && strings.Contains(req.User, "角色：吴月娘") {
		return "CTRL {\"action\":\"speak\",\"reason\":\"重复追问\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0},\"task_status\":\"continue\"}\nTEXT\n" + m.line, nil
	}
	return fakeComplete(req)
}

func (m repeatedModeratorLineModel) CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	out, err := m.Complete(ctx, req)
	if err == nil && onDelta != nil {
		onDelta(out)
	}
	return out, err
}

func (fakeModel) CompleteStream(_ context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	out, err := fakeComplete(req)
	if err == nil && onDelta != nil {
		onDelta(out)
	}
	return out, err
}

func fakeComplete(req ModelRequest) (string, error) {
	if strings.Contains(req.System, "私有思考模型") {
		if strings.Contains(req.User, "林老师") {
			return `{"summary":"推进当前事项，先给生活类比。","memory_text":"","urgency":1,"should_react":true,"reaction_kind":"initiate","teaching_focus":"当前事项"}`, nil
		}
		return `{"summary":"生活记忆被当前小节触发，适合短句插话。","memory_text":"排队和搅拌的经验","urgency":0.7,"should_react":true,"reaction_kind":"aside","teaching_focus":""}`, nil
	}
	if strings.Contains(req.User, "角色：林老师") {
		return "CTRL {\"action\":\"speak\",\"reason\":\"role-duty\",\"reaction_window\":{\"action\":\"open\",\"max_turns\":1},\"task_status\":\"complete\",\"yield_floor_ms\":1}\nTEXT\n我们先用生活类比讲清楚这个小节，再把它放回 AES 流程里。", nil
	}
	if strings.Contains(req.User, "already answered") {
		return "CTRL {\"action\":\"silence\",\"reason\":\"covered-by-new-event\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0}}", nil
	}
	if strings.Contains(req.User, "当前短反应窗口已关闭") && !strings.Contains(req.User, "角色：林老师") {
		return "CTRL {\"action\":\"note\",\"reason\":\"private-note\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0}}\nTEXT\n我先把这个联想记在自己的笔记里，等老师讲到这里再确认。", nil
	}
	return "CTRL {\"action\":\"speak\",\"reason\":\"memory-trigger\",\"reaction_window\":{\"action\":\"close\",\"max_turns\":0}}\nTEXT\n这个说法让我想到一个日常画面，我先用它确认自己有没有理解。", nil
}

func TestRuntimeCompletesTaskSceneWithFakeModel(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.SpeakerCooldownMS = 0
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	runPumpUntil(t, rt, func() bool { return rt.Done })
	if !rt.Done {
		t.Fatalf("expected scene to complete, log:\n%s", renderLog(rt, 100, 0))
	}
	if len(rt.Log) < 8 {
		t.Fatalf("expected public log to grow, got %d events", len(rt.Log))
	}
	for _, agent := range rt.Scene.Agents {
		if len(agent.Memories) == 0 {
			t.Fatalf("expected %s to have normalized memories", agent.Name)
		}
	}
}

func TestSceneLoadsReactionWindowConfig(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !scene.Reaction.Enabled {
		t.Fatal("expected reaction window to be enabled")
	}
	if scene.Reaction.DefaultMaxTurns != 1 {
		t.Fatalf("expected default max turns 1, got %d", scene.Reaction.DefaultMaxTurns)
	}
	if scene.Scheduler.ThinkIntervalMS != 8000 {
		t.Fatalf("expected think interval 8000, got %d", scene.Scheduler.ThinkIntervalMS)
	}
	if scene.Scheduler.MaxConcurrentThinks != 4 {
		t.Fatalf("expected max concurrent thinks 4, got %d", scene.Scheduler.MaxConcurrentThinks)
	}
}

func TestSchedulerStartAgentsRestrictsOnlyInitialThink(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.StartAgents = []string{"an"}
	scene.Scheduler.MaxConcurrentThinks = 4
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)

	rt.scheduleDueThinks(now)
	if rt.InFlightThinks != 1 {
		t.Fatalf("expected only one starter think, got %d", rt.InFlightThinks)
	}
	if rt.AgentStates["an"].Mode != AgentThinking {
		t.Fatalf("expected starter an thinking, got %s", rt.AgentStates["an"].Mode)
	}
}

func TestInitialStartGateWaitsForPublicEvent(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.StartAgents = []string{"lin"}
	scene.Scheduler.MaxConcurrentThinks = 4
	scene.Scheduler.ThinkJitterMS = 0
	release := make(chan struct{})
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingThinkModel{release: release})
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)

	rt.Pump(now)
	rt.Pump(now.Add(time.Second))
	if rt.InFlightThinks != 1 {
		t.Fatalf("expected only starter think before first public event, got %d", rt.InFlightThinks)
	}
	for _, id := range []string{"an", "tang", "hao"} {
		if rt.AgentStates[id].Mode == AgentThinking {
			t.Fatalf("expected %s not to think before first public event", id)
		}
	}
	close(release)
}

func TestSceneLoadsInitialStateStartAgents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scene.xml")
	raw := `<scene id="mini" title="Mini">
  <setting>room</setting>
  <topic>topic</topic>
  <scheduler start-agents="an" />
  <initial-state>
    <start agent="lin" />
    <start agent="an" />
  </initial-state>
  <agents>
    <agent id="lin" name="林老师" role="teacher"><public></public><private></private></agent>
    <agent id="an" name="安然" role="student"><public></public><private></private></agent>
  </agents>
</scene>`
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	scene, err := LoadScene(path)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(scene.Scheduler.StartAgents, ",")
	if got != "an,lin" {
		t.Fatalf("expected deduped start agents from attr and initial-state, got %q", got)
	}
}

func TestStudentPromptsIncludePublicProgressConstraint(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	student := scene.Agents[1]
	task := &scene.Tasks[0]
	thinkPrompt := buildThinkPrompt(scene, student, task, nil, nil, ReactionWindow{}, nil, false)
	if !strings.Contains(thinkPrompt, "当前小节已被主持公开讲出：false") {
		t.Fatalf("expected think prompt to include public progress state, got:\n%s", thinkPrompt)
	}
	if !strings.Contains(thinkPrompt, "意识流短句/词组") {
		t.Fatalf("expected think prompt to constrain short inner monologue, got:\n%s", thinkPrompt)
	}
	if !strings.Contains(thinkPrompt, "不能像已经听过一样复述结论") {
		t.Fatalf("expected think prompt to constrain pre-public knowledge, got:\n%s", thinkPrompt)
	}
	speakPrompt := buildSpeakPrompt(scene, student, task, ThinkOutput{Summary: "想确认"}, nil, ReactionWindow{}, nil, false, 1, 1)
	if !strings.Contains(speakPrompt, "只允许基于公共日志已经出现的内容说话") {
		t.Fatalf("expected speak prompt to constrain public knowledge, got:\n%s", speakPrompt)
	}
	for _, want := range []string{"不要人名冒号", "note 时只写记下的内容", "跟随自己的公开设定", "优先 action: note", "本角色当前小节已公开发言次数：1"} {
		if !strings.Contains(speakPrompt, want) {
			t.Fatalf("expected speak prompt to include %q, got:\n%s", want, speakPrompt)
		}
	}
	teacherPrompt := buildSpeakPrompt(scene, scene.Agents[0], task, ThinkOutput{Summary: "推进"}, nil, ReactionWindow{}, nil, true, 0, 0)
	for _, want := range []string{"不要自行宣布下课", "不要因为学生提到后续术语就越级详讲后续小节", "当前小节是唯一要完成的清单项", "stay_on_task:true", "reaction_window action:none max_turns:0", "偏题、过深或重复追问不要展开", "task_status", "complete_task", "下一小节：key-expansion", "不要口头跳到其他清单项", "一边口头转场一边保持 continue"} {
		if !strings.Contains(teacherPrompt, want) {
			t.Fatalf("expected moderator speak prompt to include %q, got:\n%s", want, teacherPrompt)
		}
	}
}

func TestParseSpeakOutputAllowsBlankLineBetweenControlAndText(t *testing.T) {
	fallback := SpeakOutput{ShouldSpeak: false, Priority: 0.4, Kind: "aside"}
	out := parseSpeakOutput("CTRL {\"action\":\"speak\",\"reason\":\"短因\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0}}\n\nTEXT 啊，是这样。", fallback)
	if out.Action != "speak" {
		t.Fatalf("expected parsed action, got %q", out.Action)
	}
	if out.Reason != "短因" {
		t.Fatalf("expected parsed reason, got %q", out.Reason)
	}
	if out.Text != "啊，是这样。" {
		t.Fatalf("expected parsed text, got %q", out.Text)
	}
}

func TestParseSpeakOutputAllowsMultilineControlBlock(t *testing.T) {
	fallback := SpeakOutput{ShouldSpeak: true, Priority: 1, Kind: "initiate", Text: "fallback", Reason: "role-duty"}
	out := parseSpeakOutput("CTRL\naction: speak\nreason: 回应疑问\nreaction_window: action: none max_turns: 0\nstay_on_task: true\nshift_focus: true\ntask_status: complete\ncomplete_task: true\n\n你说得对，那个比喻不能画等号。", fallback)
	if out.Action != "speak" {
		t.Fatalf("expected parsed action, got %q", out.Action)
	}
	if out.Reason != "回应疑问" {
		t.Fatalf("expected parsed reason, got %q", out.Reason)
	}
	if out.Reaction.Action != "none" || out.Reaction.MaxTurns != 0 {
		t.Fatalf("expected parsed reaction none/0, got %#v", out.Reaction)
	}
	if !out.StayOnTask {
		t.Fatal("expected parsed stay_on_task")
	}
	if !out.ShiftFocus {
		t.Fatal("expected parsed shift_focus")
	}
	if out.TaskStatus != "complete" || !out.CompleteTask {
		t.Fatalf("expected parsed explicit completion, got status=%q complete=%v", out.TaskStatus, out.CompleteTask)
	}
	if out.Text != "你说得对，那个比喻不能画等号。" {
		t.Fatalf("expected parsed text, got %q", out.Text)
	}
}

func TestTaskStatusDefaultsToContinue(t *testing.T) {
	out := normalizeTaskStatus(SpeakOutput{})
	if out != "continue" {
		t.Fatalf("expected default task status continue, got %q", out)
	}
	out = normalizeTaskStatus(SpeakOutput{CompleteTask: true})
	if out != "complete" {
		t.Fatalf("expected complete_task true to complete, got %q", out)
	}
}

func TestModeratorFallbackTextPrefersTeachingFocusOverTaskCopy(t *testing.T) {
	task := &Task{ID: "key-expansion", Text: "讲清楚密钥扩展：一把原始钥匙会派生出每一轮要用的小钥匙"}
	text := moderatorFallbackText(task, ThinkOutput{TeachingFocus: "像一把总钥匙慢慢配出每一轮的小钥匙"})
	if strings.Contains(text, task.Text) {
		t.Fatalf("expected fallback text to avoid copying task text verbatim, got %q", text)
	}
	if !strings.Contains(text, "总钥匙") {
		t.Fatalf("expected fallback text to use teaching focus, got %q", text)
	}
}

func TestOpenReactionWindowAllowsMoreThanOneSilenceBeforeClose(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	student := scene.Agents[1]
	rt.openReactionWindow("mix-columns", 2, "test")
	if rt.Reaction.MaxSilence != 2 {
		t.Fatalf("expected max silence to scale with turn budget, got %d", rt.Reaction.MaxSilence)
	}
	rt.observeReactionSilence(student, "first silence")
	if !rt.Reaction.Open {
		t.Fatal("expected reaction window to stay open after first silence")
	}
	rt.observeReactionSilence(student, "second silence")
	if rt.Reaction.Open {
		t.Fatal("expected reaction window to close after silence budget is exhausted")
	}
}

func TestOpenReactionWithZeroTurnsNormalizesToNone(t *testing.T) {
	out := normalizeReactionOutput(SpeakOutput{
		Reaction: ReactionOutput{Action: "open", MaxTurns: 0},
	})
	if out.Action != "none" {
		t.Fatalf("expected open with zero turns to normalize to none, got %q", out.Action)
	}
}

func TestPublicTurnDebtReducesStudentPriority(t *testing.T) {
	if got := applyPublicTurnDebt(0.8, 0); got != 0.8 {
		t.Fatalf("expected no debt to keep priority, got %.2f", got)
	}
	got := applyPublicTurnDebt(0.8, 1)
	if got >= 0.8 || got <= 0 {
		t.Fatalf("expected one public turn to reduce but preserve priority, got %.2f", got)
	}
}

func TestAddressedParticipantGetsPriorityBoost(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.appendPublicEvent("吴月娘", "speak", "瓶儿，你且说说昨夜是谁进过你房。")
	pinger := rt.agentByID("pinger")
	if !rt.recentPublicAddressed(pinger) {
		t.Fatal("expected pinger to be detected as addressed")
	}
	base := Intent{AgentID: "pinger", Kind: "speak", Priority: 0.7, Text: "我昨夜并未叫人进房。"}
	got := rt.applyRepeatPenalty(base)
	if got != base.Priority {
		t.Fatalf("expected no repeat penalty for fresh addressed reply, got %.2f", got)
	}
}

func TestCleanSpeakerTextRejectsOtherSpeakerLabel(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	text, ok := rt.cleanSpeakerText(rt.agentByID("pinger"), "潘金莲：我不过是替她着急。")
	if ok || text != "" {
		t.Fatalf("expected cross-speaker label to be rejected, got ok=%v text=%q", ok, text)
	}
	text, ok = rt.cleanSpeakerText(rt.agentByID("pinger"), "李瓶儿：我心里慌得很。")
	if !ok || text != "我心里慌得很。" {
		t.Fatalf("expected own speaker label to be stripped, got ok=%v text=%q", ok, text)
	}
	text, ok = rt.cleanSpeakerText(rt.agentByID("ximen"), "六娘子，你这话可就不对了。")
	if ok || text != "" {
		t.Fatalf("expected forbidden address for jinlian to be rejected, got ok=%v text=%q", ok, text)
	}
}

func TestRepeatPenaltyReducesSimilarRecentSpeech(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.appendPublicEvent("潘金莲", "speak", "姐姐问得这样仔细，倒像是我做了什么亏心事似的。")
	intent := Intent{AgentID: "jinlian", Kind: "speak", Priority: 0.8, Text: "姐姐问得这样仔细倒像是我做了什么亏心事似的呀。"}
	got := rt.applyRepeatPenalty(intent)
	if got >= intent.Priority {
		t.Fatalf("expected repeat penalty to reduce priority, got %.2f from %.2f", got, intent.Priority)
	}
}

func TestPrivateActionDoesNotConsumeReactionTurn(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.openReactionWindow("find-truth", 2, "test")
	rt.applyChosenIntent(Intent{
		AgentID: "daian",
		Kind:    "inner",
		Text:    "这事我不能说。",
		Reason:  "怕惹祸",
	}, "test")
	if rt.Reaction.UsedTurns != 0 {
		t.Fatalf("expected private action not to consume reaction turn, got %d", rt.Reaction.UsedTurns)
	}
}

func TestReactionWindowClosesAfterDefaultTurnBudget(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.MaxConcurrentThinks = 1
	scene.Scheduler.SpeakerCooldownMS = 0
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})

	runPumpUntil(t, rt, func() bool { return rt.Reaction.Open })
	if !rt.Reaction.Open {
		t.Fatal("expected moderator task speech to open reaction window")
	}
	if rt.Reaction.MaxTurns != 1 {
		t.Fatalf("expected reaction max turns 1, got %d", rt.Reaction.MaxTurns)
	}

	runPumpUntil(t, rt, func() bool { return !rt.Reaction.Open && len(rt.Log) >= 4 })
	if rt.Reaction.Open {
		t.Fatal("expected one participant response to close reaction window")
	}

	runPumpUntil(t, rt, func() bool { return rt.Reaction.Open && rt.Reaction.TaskID == "key-expansion" })
	if rt.Reaction.TaskID != "key-expansion" {
		t.Fatalf("expected next moderator speech to open key-expansion window, got %q", rt.Reaction.TaskID)
	}
}

func TestFocusTaskUsesOpenReactionWindowTask(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.LastTaskID = "key-expansion"
	rt.openReactionWindow("lin", "shift-rows", 2, "test")

	task := rt.focusTask()
	if task == nil || task.ID != "shift-rows" {
		t.Fatalf("expected focus task to follow reaction window task, got %v", taskID(task))
	}

	thought := rt.think(rt.agentByID("an"), nil)
	if thought.TaskID != "shift-rows" {
		t.Fatalf("expected participant think to target open reaction task, got %q", thought.TaskID)
	}
}

func TestRuntimeTracksAgentStateAndEventCursors(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.MaxConcurrentThinks = 1
	scene.Scheduler.SpeakerCooldownMS = 0
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	if rt.latestEventID() != 2 {
		t.Fatalf("expected two initial public events, got %d", rt.latestEventID())
	}
	for _, agent := range scene.Agents {
		state := rt.AgentStates[agent.ID]
		if state == nil {
			t.Fatalf("missing state for %s", agent.ID)
		}
		if state.Mode != AgentListening {
			t.Fatalf("expected %s listening, got %s", agent.ID, state.Mode)
		}
		if state.LastObservedEventID != 2 {
			t.Fatalf("expected %s observed event 2, got %d", agent.ID, state.LastObservedEventID)
		}
	}

	runPumpUntil(t, rt, func() bool { return rt.latestEventID() >= 3 })
	if rt.latestEventID() != 3 {
		t.Fatalf("expected chosen speech to append event 3, got %d", rt.latestEventID())
	}
	teacher := rt.AgentStates["lin"]
	if teacher == nil {
		t.Fatal("missing moderator state")
	}
	if teacher.ThinkSnapshotEventID < 2 {
		t.Fatalf("expected moderator think snapshot at least 2, got %d", teacher.ThinkSnapshotEventID)
	}
	if teacher.LastObservedEventID != 3 {
		t.Fatalf("expected moderator observed latest event 3, got %d", teacher.LastObservedEventID)
	}
	if teacher.Mode != AgentCooldown && teacher.Mode != AgentThinking {
		t.Fatalf("expected moderator cooldown or background thinking after speaking, got %s", teacher.Mode)
	}
}

func TestArbiterChosenLogsCandidateCount(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "run.jsonl")
	logger, err := OpenRunLogger(logPath)
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{}, logger)
	rt.Intents = []Intent{
		{AgentID: "an", Kind: "aside", Priority: 0.3, Text: "a", Reason: "low"},
		{AgentID: "tang", Kind: "aside", Priority: 0.7, Text: "b", Reason: "high"},
		{AgentID: "hao", Kind: "aside", Priority: 0.5, Text: "c", Reason: "mid"},
	}

	rt.arbitratePendingIntents()
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"event":"arbiter.chosen"`) {
		t.Fatalf("expected arbiter chosen event, got %s", raw)
	}
	if !strings.Contains(string(raw), `"candidates":3`) {
		t.Fatalf("expected candidates=3, got %s", raw)
	}
}

func TestArbiterPrefersAddressedParticipant(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.appendPublicEvent("吴月娘", "speak", "李瓶儿，你来回个话。")
	rt.Intents = []Intent{
		{AgentID: "jinlian", Kind: "speak", Priority: 0.7, Text: "我也有话说。"},
		{AgentID: "pinger", Kind: "speak", Priority: 0.7, Text: "姐姐问得是。"},
	}
	rt.arbitratePendingIntents()
	if len(rt.Log) < 3 {
		t.Fatal("expected a chosen public event")
	}
	if got := rt.Log[len(rt.Log)-1].Speaker; got != "李瓶儿" {
		t.Fatalf("expected addressed participant to win arbitration, got %s", got)
	}
}

func TestPumpSchedulesDueThinksWithoutBlocking(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.MaxConcurrentThinks = 1
	release := make(chan struct{})
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingThinkModel{release: release})
	now := time.Date(2026, 6, 7, 12, 0, 0, 0, time.UTC)

	rt.Pump(now)
	if rt.InFlightThinks != 1 {
		t.Fatalf("expected one in-flight think, got %d", rt.InFlightThinks)
	}
	if rt.AgentStates["lin"].Mode != AgentThinking {
		t.Fatalf("expected lin thinking, got %s", rt.AgentStates["lin"].Mode)
	}

	done := make(chan struct{})
	go func() {
		rt.Pump(now.Add(100 * time.Millisecond))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Pump blocked while a think was in flight")
	}

	close(release)
	deadline := time.After(2 * time.Second)
	for rt.InFlightThinks != 0 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for async think result")
		default:
			rt.Pump(now.Add(200 * time.Millisecond))
			time.Sleep(10 * time.Millisecond)
		}
	}
	if _, ok := rt.Thoughts["lin"]; !ok {
		t.Fatal("expected collected thought for lin")
	}
}

func TestPumpDoesNotRethinkSamePublicSnapshot(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.MaxConcurrentThinks = 1
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)

	for _, state := range rt.AgentStates {
		state.ThinkSnapshotEventID = rt.latestEventID()
		state.NextThinkDueAt = now
	}
	rt.scheduleDueThinks(now.Add(time.Second))
	if rt.InFlightThinks != 0 {
		t.Fatalf("expected no repeated think for unchanged public snapshot, got %d", rt.InFlightThinks)
	}
}

func TestReactionWindowDoesNotBlockTeacherBackgroundThink(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.MaxConcurrentThinks = 4
	scene.Scheduler.ThinkJitterMS = 0
	release := make(chan struct{})
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingThinkModel{release: release})
	rt.openReactionWindow("sbox", 1, "test")
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)

	rt.Pump(now)
	if rt.AgentStates["lin"].Mode != AgentThinking {
		t.Fatalf("expected moderator to think in background during reaction window, got %s", rt.AgentStates["lin"].Mode)
	}
	close(release)
	deadline := time.After(2 * time.Second)
	for rt.InFlightThinks != 0 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for background thinks")
		default:
			rt.Pump(now.Add(20 * time.Millisecond))
			time.Sleep(5 * time.Millisecond)
		}
	}
	rt.openReactionWindow("sbox", 1, "test")
	for id, state := range rt.AgentStates {
		if id != "lin" {
			state.PendingThought = nil
			state.PendingSpeakIntent = nil
		}
	}

	rt.createSpeakCandidates()
	if state := rt.AgentStates["lin"]; state.PendingSpeakIntent != nil || state.Mode == AgentAwaitingArbiter {
		t.Fatalf("expected reaction window to block moderator speaking, state=%s intent=%v", state.Mode, state.PendingSpeakIntent)
	}
}

func TestSpeakAndNoteGatesRunWithoutBlockingEachOther(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingSpeakModel{release: release})
	teacher := scene.Agents[0]
	student := scene.Agents[1]
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)

	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "teacher speak",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:     "teacher speak",
			ShouldReact: true,
			Urgency:     1,
		},
	}
	rt.AgentStates[student.ID].PendingThought = &Thought{
		AgentID:              student.ID,
		Summary:              "student note",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:     "student note",
			ShouldReact: true,
			Urgency:     0.8,
		},
	}

	done := make(chan struct{})
	go func() {
		rt.createSpeakCandidates()
		rt.createNoteCandidates()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("gate scheduling blocked while model call was in flight")
	}
	if rt.AgentStates[teacher.ID].Mode != AgentSpeakGate {
		t.Fatalf("expected moderator to enter speak gate, got %s", rt.AgentStates[teacher.ID].Mode)
	}
	if rt.AgentStates[student.ID].Mode != AgentSpeakGate {
		t.Fatalf("expected participant note to enter speak gate, got %s", rt.AgentStates[student.ID].Mode)
	}

	close(release)
	deadline := time.After(2 * time.Second)
	for len(rt.PrivateEvents) == 0 || len(rt.Log) < 3 {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for concurrent note and speak, log:\n%s", renderLog(rt, 100, 0))
		default:
			rt.Pump(now.Add(100 * time.Millisecond))
			time.Sleep(10 * time.Millisecond)
		}
	}
	if len(rt.PrivateEvents) != 1 {
		t.Fatalf("expected one note, got %d", len(rt.PrivateEvents))
	}
}

func TestTeacherYieldFloorBlocksSpeechButKeepsThought(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	intent := Intent{
		AgentID: "lin",
		Kind:    "initiate",
		TaskID:  "sbox",
		Text:    "同学们可以先问一个问题。",
		Reaction: ReactionOutput{
			Action:   "open",
			MaxTurns: 1,
		},
		YieldFloorMS: 4000,
	}
	rt.applyReactionAfterSpeech(intent)
	teacher := scene.Agents[0]
	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "准备补充解释",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "准备补充解释",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[teacher.ID].PendingSpeakIntent != nil {
		t.Fatal("expected yielded moderator not to create a speak candidate")
	}
	if rt.AgentStates[teacher.ID].PendingThought == nil {
		t.Fatal("expected yielded moderator thought to remain pending")
	}
}

func TestTeacherOldTaskThoughtIsDroppedAfterTaskAdvances(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.completeTask("sbox")
	rt.LastTaskID = "key-expansion"
	teacher := scene.Agents[0]
	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "旧的 S-box 收束",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "旧的 S-box 收束",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[teacher.ID].PendingThought != nil {
		t.Fatal("expected old moderator thought to be dropped after focus task advanced")
	}
	if rt.AgentStates[teacher.ID].PendingSpeakIntent != nil {
		t.Fatal("expected old moderator thought not to become a speak intent")
	}
	if len(rt.Intents) != 0 {
		t.Fatalf("expected no pending intents for stale moderator thought, got %d", len(rt.Intents))
	}
}

func TestTeacherThoughtMatchingLastTaskIDIsNotStale(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.completeTask("sbox")
	rt.LastTaskID = "sbox"
	teacher := scene.Agents[0]
	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "关于 S-box 的收束",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "关于 S-box 的收束",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[teacher.ID].PendingThought == nil {
		t.Fatal("thought matching LastTaskID should not be dropped, even when focus task has advanced")
	}
}

func TestTeacherCanStayOnTaskWithoutCompletingIt(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.applyChosenIntent(Intent{
		AgentID:    "lin",
		Kind:       "initiate",
		TaskID:     "sbox",
		Text:       "这个问题先停一下，我们再把 S-box 拆成两步看。",
		Reason:     "停留讲解",
		StayOnTask: true,
		Reaction: ReactionOutput{
			Action: "none",
		},
	}, "test")

	if scene.Tasks[0].Complete {
		t.Fatal("expected stay_on_task moderator speech not to complete current task")
	}
	if rt.nextTask() == nil || rt.nextTask().ID != "sbox" {
		t.Fatalf("expected focus to remain on sbox, got %s", taskID(rt.nextTask()))
	}
	if rt.Reaction.Open {
		t.Fatal("expected reaction window to remain closed when moderator requested none")
	}
}

func TestTeacherSpeechDoesNotCompleteTaskWithoutExplicitStatus(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.applyChosenIntent(Intent{
		AgentID:    "lin",
		Kind:       "initiate",
		TaskID:     "sbox",
		Text:       "这一段先讲到这里，看看大家怎么理解。",
		Reason:     "片段讲解",
		TaskStatus: "continue",
		Reaction: ReactionOutput{
			Action: "none",
		},
	}, "test")

	if scene.Tasks[0].Complete {
		t.Fatal("expected moderator speech without explicit completion not to complete current task")
	}
	if rt.Done {
		t.Fatal("expected scene not to finish without explicit task completion")
	}
}

func TestTeacherSpeechCompletesTaskWithExplicitStatus(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.applyChosenIntent(Intent{
		AgentID:      "lin",
		Kind:         "initiate",
		TaskID:       "sbox",
		Text:         "这一节到这里可以收束。",
		Reason:       "完成小节",
		TaskStatus:   "complete",
		CompleteTask: true,
		Reaction: ReactionOutput{
			Action: "none",
		},
	}, "test")

	if !scene.Tasks[0].Complete {
		t.Fatal("expected explicit completion to complete current task")
	}
	if rt.LastTaskID != "sbox" {
		t.Fatalf("expected LastTaskID sbox, got %q", rt.LastTaskID)
	}
}

func TestLooseSceneDoesNotAutoFinishWhenTasksComplete(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.TaskPolicy = TaskPolicyLoose
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	for i := range rt.Scene.Tasks {
		rt.Scene.Tasks[i].Complete = true
	}
	rt.Done = rt.shouldFinishAfterTasks()
	if rt.Done {
		t.Fatal("expected loose scene not to auto-finish even when tasks are marked complete")
	}
}

func TestLooseSceneCanShiftFocusWithoutCompletingTask(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.TaskPolicy = TaskPolicyLoose
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.applyChosenIntent(Intent{
		AgentID:    "yueniang",
		Kind:       "initiate",
		TaskID:     "find-truth",
		Text:       "这条线先按下，叫玳安来说。",
		Reason:     "转问玳安",
		ShiftFocus: true,
		Reaction:   ReactionOutput{Action: "none"},
	}, "test")
	if scene.Tasks[0].Complete {
		t.Fatal("expected shifted loose task not to be marked complete")
	}
	if !scene.Tasks[0].Shifted {
		t.Fatal("expected first loose task to be marked shifted")
	}
	task := rt.focusTask()
	if task == nil || task.ID != "state-positions" {
		t.Fatalf("expected focus to move to next loose concern, got %s", taskID(task))
	}
	if rt.Done {
		t.Fatal("expected loose scene to keep running after shift")
	}
}

func TestSceneTaskPolicyDefaultsToStrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scene.xml")
	raw := `<scene id="mini" title="Mini">
  <setting>room</setting>
  <topic>topic</topic>
  <agents>
    <agent id="lin" name="林老师" role="teacher"><public></public><private></private></agent>
  </agents>
</scene>`
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	scene, err := LoadScene(path)
	if err != nil {
		t.Fatal(err)
	}
	if scene.TaskPolicy != TaskPolicyStrict {
		t.Fatalf("expected default task policy strict, got %q", scene.TaskPolicy)
	}
}

func TestTeacherStayOnTaskBudgetEventuallyForcesProgress(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, staySpeakModel{})
	teacher := scene.Agents[0]
	rt.stayTurns["sbox"] = 2
	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "还想继续停留",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "还想继续停留",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}

	intent, ok := rt.speakGate(teacher, *rt.AgentStates[teacher.ID].PendingThought)
	if !ok {
		t.Fatal("expected moderator fallback speak intent")
	}
	if intent.StayOnTask {
		t.Fatal("expected stay_on_task to be disabled after budget is exhausted")
	}
}

func TestLateTeacherSpeakResultAfterTaskAdvancesIsDropped(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingSpeakModel{release: release, entered: entered})
	teacher := scene.Agents[0]
	rt.AgentStates[teacher.ID].PendingThought = &Thought{
		AgentID:              teacher.ID,
		Summary:              "准备讲 S-box",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "准备讲 S-box",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[teacher.ID].Mode != AgentSpeakGate {
		t.Fatalf("expected moderator to enter speak gate, got %s", rt.AgentStates[teacher.ID].Mode)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for moderator speak gate model call")
	}
	beforePublic := len(rt.Log)
	rt.completeTask("sbox")
	rt.LastTaskID = "sbox"
	close(release)
	deadline := time.After(2 * time.Second)
	for rt.AgentStates[teacher.ID].Mode != AgentListening {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for late moderator result to be collected, state=%s", rt.AgentStates[teacher.ID].Mode)
		default:
			rt.collectCompletedSpeakGates()
			time.Sleep(10 * time.Millisecond)
		}
	}

	if len(rt.Log) != beforePublic {
		t.Fatalf("expected late moderator result to stay out of public log, got %d public events before and %d after", beforePublic, len(rt.Log))
	}
	if rt.AgentStates[teacher.ID].PendingSpeakIntent != nil {
		t.Fatal("expected late moderator result not to remain pending for arbitration")
	}
}

func TestPendingThoughtCanSpeakWhenReactionWindowOpens(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingSpeakModel{release: release})
	student := scene.Agents[1]
	rt.AgentStates[student.ID].PendingThought = &Thought{
		AgentID:              student.ID,
		Summary:              "已经想好一个短回应",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "已经想好一个短回应",
			MemoryText:   "替换暗号",
			ShouldReact:  true,
			ReactionKind: "aside",
			Urgency:      0.8,
		},
	}
	rt.openReactionWindow("sbox", 1, "test")

	rt.createSpeakCandidates()
	if rt.AgentStates[student.ID].Mode != AgentSpeakGate {
		t.Fatalf("expected already-ready participant thought to enter speak gate when reaction window opens, got %s", rt.AgentStates[student.ID].Mode)
	}
	close(release)
}

func TestLateStudentSpeakResultAfterReactionWindowClosesIsDropped(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingSpeakModel{release: release, entered: entered})
	student := scene.Agents[1]
	rt.openReactionWindow("sbox", 1, "test")
	rt.AgentStates[student.ID].PendingThought = &Thought{
		AgentID:              student.ID,
		Summary:              "窗口里想插一句",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "窗口里想插一句",
			MemoryText:   "替换暗号",
			ShouldReact:  true,
			ReactionKind: "aside",
			Urgency:      0.8,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[student.ID].Mode != AgentSpeakGate {
		t.Fatalf("expected participant to enter speak gate, got %s", rt.AgentStates[student.ID].Mode)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for participant speak gate model call")
	}
	beforePublic := len(rt.Log)
	rt.closeReactionWindow("test_consumed")
	close(release)
	deadline := time.After(2 * time.Second)
	for rt.AgentStates[student.ID].Mode != AgentListening {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for late result to be collected, state=%s", rt.AgentStates[student.ID].Mode)
		default:
			rt.collectCompletedSpeakGates()
			time.Sleep(10 * time.Millisecond)
		}
	}

	if len(rt.Log) != beforePublic {
		t.Fatalf("expected late participant result to stay out of public log, got %d public events before and %d after", beforePublic, len(rt.Log))
	}
	if rt.AgentStates[student.ID].PendingSpeakIntent != nil {
		t.Fatal("expected late participant result not to remain pending for arbitration")
	}
}

func TestLateStudentSpeakResultAfterReactionWindowReopensIsDropped(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, blockingSpeakModel{release: release, entered: entered})
	student := scene.Agents[1]
	rt.openReactionWindow("sbox", 1, "first")
	firstEpoch := rt.Reaction.Epoch
	rt.AgentStates[student.ID].PendingThought = &Thought{
		AgentID:              student.ID,
		Summary:              "窗口里想插一句",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "窗口里想插一句",
			MemoryText:   "替换暗号",
			ShouldReact:  true,
			ReactionKind: "aside",
			Urgency:      0.8,
		},
	}

	rt.createSpeakCandidates()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for participant speak gate model call")
	}
	beforePublic := len(rt.Log)
	rt.closeReactionWindow("first_consumed")
	rt.openReactionWindow("key-expansion", 1, "second")
	if rt.Reaction.Epoch == firstEpoch {
		t.Fatal("expected reopened reaction window to get a new epoch")
	}
	close(release)
	deadline := time.After(2 * time.Second)
	for rt.AgentStates[student.ID].Mode != AgentListening {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for late result to be collected, state=%s", rt.AgentStates[student.ID].Mode)
		default:
			rt.collectCompletedSpeakGates()
			time.Sleep(10 * time.Millisecond)
		}
	}

	if len(rt.Log) != beforePublic {
		t.Fatalf("expected stale reaction result to stay out of public log, got %d public events before and %d after", beforePublic, len(rt.Log))
	}
}

func TestStudentNoteOutsideReactionWindowStaysOutOfPublicLog(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	student := scene.Agents[1]
	rt.AgentStates[student.ID].PendingThought = &Thought{
		AgentID:              student.ID,
		Summary:              "窗口外先想好但不抢话",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "窗口外先想好但不抢话",
			MemoryText:   "替换暗号",
			ShouldReact:  true,
			ReactionKind: "aside",
			Urgency:      0.8,
		},
	}

	rt.createSpeakCandidates()
	if rt.AgentStates[student.ID].PendingSpeakIntent != nil {
		t.Fatal("expected note-only participant to be skipped by createSpeakCandidates")
	}
	if rt.AgentStates[student.ID].PendingThought == nil {
		t.Fatal("expected note-only participant pending thought to be preserved for note phase")
	}
	rt.arbitratePendingIntents()
	beforePublic := len(rt.Log)
	rt.createNoteCandidates()
	runPumpUntil(t, rt, func() bool { return len(rt.PrivateEvents) == 1 })
	if len(rt.Log) != beforePublic {
		t.Fatalf("expected note to stay out of public log, got %d public events before and %d after", beforePublic, len(rt.Log))
	}
	if len(rt.PrivateEvents) != 1 {
		t.Fatalf("expected one private note, got %d", len(rt.PrivateEvents))
	}
}

func TestSpeakGateDropsSilencedThought(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	agent := scene.Agents[1]
	thought := Thought{
		AgentID:              agent.ID,
		Summary:              "想问一个已经被回答的问题",
		TaskID:               "sbox",
		ReadyAt:              1,
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "想问一个已经被回答的问题",
			ShouldReact:  true,
			ReactionKind: "aside",
			Urgency:      0.9,
		},
	}
	rt.appendPublicEvent("Scene", "system", "already answered")

	if _, ok := rt.speakGate(agent, thought); ok {
		t.Fatal("expected silenced thought to create no intent")
	}
}

func TestPumpCreatesSpeakCandidateAndAppendsSpeech(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.MaxConcurrentThinks = 1
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	now := time.Date(2026, 6, 7, 12, 0, 0, 0, time.UTC)

	rt.Pump(now)
	deadline := time.After(2 * time.Second)
	for len(rt.Log) < 3 {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for async speech, log:\n%s", renderLog(rt, 100, 0))
		default:
			rt.Pump(now.Add(100 * time.Millisecond))
			time.Sleep(10 * time.Millisecond)
		}
	}
	if rt.Log[len(rt.Log)-1].Speaker == "Scene" {
		t.Fatalf("expected agent speech, got log:\n%s", renderLog(rt, 100, 0))
	}
	if rt.Tick == 0 {
		t.Fatal("expected pump to advance runtime tick")
	}
}

func TestRenderLogUsesEventIDsNotZeroTicks(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	out := renderLog(rt, 120, 0)
	if strings.Contains(out, "00 Scene") {
		t.Fatalf("expected public log to use event ids instead of zero ticks:\n%s", out)
	}
	if !strings.Contains(out, "01 Scene") || !strings.Contains(out, "02 Scene") {
		t.Fatalf("expected numbered scene events, got:\n%s", out)
	}
}

func TestModeratorRepeatedLineIsSkipped(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	line := "六姐，你方才说春梅早起告诉你瓶儿屋里闹贼，那春梅几时到你跟前说的这话？"
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, repeatedModeratorLineModel{line: line})
	agent := rt.agentByID("yueniang")
	rt.appendPublicEvent(agent.Name, "speak", line)
	thought := Thought{
		AgentID:              agent.ID,
		Summary:              "继续追问同一句",
		TaskID:               "find-truth",
		ThinkSnapshotEventID: rt.latestEventID(),
		Output: ThinkOutput{
			Summary:      "继续追问同一句",
			ShouldReact:  true,
			ReactionKind: "initiate",
			Urgency:      1,
		},
	}
	intent, ok := rt.runSpeakGate(agent, thought)
	if ok || intent.Text != "" {
		t.Fatalf("expected repeated moderator line to be skipped, got ok=%v intent=%#v", ok, intent)
	}
}

func TestRuntimeSaveLogWritesTimeline(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	runPumpUntil(t, rt, func() bool { return len(rt.Log) >= 3 })
	path := filepath.Join(t.TempDir(), "run.md")
	if err := rt.SaveLog(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"# timeline", "Scene:", "林老师:", "## latest thoughts", `"summary"`, `"should_react"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("saved timeline missing %q:\n%s", want, text)
		}
	}
}

func TestRuntimeWritesStructuredJSONLog(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "run.jsonl")
	logger, err := OpenRunLogger(path)
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{}, logger)
	runPumpUntil(t, rt, func() bool { return len(rt.Log) >= 3 })
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"runtime.init", "agent.think_done", "agent.speak_gate_done", "arbiter.chosen", "reaction_window.opened"} {
		if !strings.Contains(text, want) {
			t.Fatalf("structured log missing %q:\n%s", want, text)
		}
	}
	for _, noisy := range []string{"agent.observe_events", "agent.state_changed", "agent.think_scheduled", `"ts"`} {
		if strings.Contains(text, noisy) {
			t.Fatalf("structured log should omit noisy field/event %q:\n%s", noisy, text)
		}
	}
}

func TestRenderableScreenHidesInternalErrorsAndShowsControls(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.Thoughts["jinlian"] = Thought{AgentID: "jinlian", Summary: "不该显示", Error: "upstream failed"}
	rt.appendPrivateEvent("jinlian", "潘金莲", "inner", "find-truth", "试探", "这事正好能拿来压瓶儿。")
	m := model{rt: rt, width: 100, height: 30, showPrivate: true, interval: 120 * time.Millisecond}

	screen := renderScreen(m)
	for _, want := range []string{"金镯子风波", "Tasks:", "运行中", "各人心里", "这事正好能拿来压瓶儿", "走神"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("screen missing %q:\n%s", want, screen)
		}
	}
	for _, bad := range []string{"llm error", "upstream failed"} {
		if strings.Contains(screen, bad) {
			t.Fatalf("screen should hide internal error %q:\n%s", bad, screen)
		}
	}
	footer := m.View()
	for _, want := range []string{"space pause/resume", "+/- speed", "p inner voices", "s stop"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("footer missing %q:\n%s", want, footer)
		}
	}
}

func TestRenderableScreenCanHidePrivateEvents(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.appendPrivateEvent("jinlian", "潘金莲", "inner", "find-truth", "试探", "这句心声不该显示。")
	screen := renderScreen(model{rt: rt, width: 100, height: 30, showPrivate: false, interval: 120 * time.Millisecond})
	if strings.Contains(screen, "这句心声不该显示") {
		t.Fatalf("expected private events to be hidden:\n%s", screen)
	}
}

func TestWebViewerSnapshotIncludesPublicState(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	rt.appendPrivateEvent("jinlian", "潘金莲", "inner", "find-truth", "试探", "这事正好能拿来压瓶儿。")
	server := &webServer{
		rt: rt,
		control: webControl{
			showPrivate: true,
			interval:    120 * time.Millisecond,
		},
	}
	snap := server.snapshot()
	if snap["title"] != "金镯子风波" {
		t.Fatalf("expected title in web snapshot, got %#v", snap["title"])
	}
	if len(snap["events"].([]map[string]any)) < 2 {
		t.Fatalf("expected public events in web snapshot, got %#v", snap["events"])
	}
	if len(snap["agents"].([]map[string]any)) != len(scene.Agents) {
		t.Fatalf("expected all agents in web snapshot")
	}
	if len(snap["private"].([]map[string]any)) != 1 {
		t.Fatalf("expected private events in web snapshot, got %#v", snap["private"])
	}
}

func TestDemoScriptStartsWebViewerWithProxy(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("scripts", "demo.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"param(", "$Scene", "$Addr", "HTTP_PROXY", "HTTPS_PROXY", "go run . --web --scene $Scene --addr $Addr"} {
		if !strings.Contains(text, want) {
			t.Fatalf("demo script missing %q:\n%s", want, text)
		}
	}
}

func runPumpUntil(t *testing.T, rt *Runtime, done func() bool) {
	t.Helper()
	now := time.Now()
	deadline := time.After(3 * time.Second)
	for !done() {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for runtime condition, log:\n%s", renderLog(rt, 100, 0))
		default:
			rt.Pump(now)
			now = now.Add(20 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestJinPingMeiSceneLoadsAndPromptsAreClean(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	if scene.TaskPolicy != TaskPolicyStrict {
		t.Fatalf("expected JPM scene to use strict task policy, got %q", scene.TaskPolicy)
	}
	jinlian := scene.Agents[1]
	if strings.Join(jinlian.Aliases, ",") != "五娘,金莲,金莲妹妹" {
		t.Fatalf("expected jinlian aliases to load, got %#v", jinlian.Aliases)
	}
	if !containsString(jinlian.ForbiddenAddr, "六姐") {
		t.Fatalf("expected jinlian forbidden addresses to include 六姐, got %#v", jinlian.ForbiddenAddr)
	}
	if scene.Prompts.TaskWord != "要查清的事" {
		t.Fatalf("expected JPM task word, got %q", scene.Prompts.TaskWord)
	}
	if len(scene.Prompts.PrivateActions) < 3 {
		t.Fatalf("expected >=3 private actions, got %d", len(scene.Prompts.PrivateActions))
	}
	classroomTerms := []string{"老师", "学生", "下课", "术语", "AES", "小节"}
	member := scene.Agents[1]
	thinkPrompt := buildThinkPrompt(scene, member, &scene.Tasks[0], nil, nil, ReactionWindow{}, nil, false)
	for _, bad := range classroomTerms {
		if strings.Contains(thinkPrompt, bad) {
			t.Fatalf("JPM think prompt should not contain %q, got:\n%s", bad, thinkPrompt)
		}
	}
	speakPrompt := buildSpeakPrompt(scene, member, &scene.Tasks[0], ThinkOutput{Summary: "盘算"}, nil, ReactionWindow{}, nil, false, 0, 0)
	for _, bad := range append(classroomTerms, "笔记") {
		if strings.Contains(speakPrompt, bad) {
			t.Fatalf("JPM speak prompt should not contain %q, got:\n%s", bad, speakPrompt)
		}
	}
	mod := scene.Agents[0]
	if !mod.Moderator {
		t.Fatal("expected yueniang to be moderator")
	}
	modPrompt := buildSpeakPrompt(scene, mod, &scene.Tasks[0], ThinkOutput{Summary: "主持"}, nil, ReactionWindow{}, nil, true, 0, 8)
	for _, want := range []string{"主持规则", "停止条件", scene.Prompts.PrivateActions[0].Label, "当前要查清的事", "下一要查清的事：state-positions", "不要把潘金莲称作六姐"} {
		if !strings.Contains(modPrompt, want) {
			t.Fatalf("JPM mod speak prompt should contain %q, got:\n%s", want, modPrompt)
		}
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.SpeakerCooldownMS = 0
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	runPumpUntil(t, rt, func() bool { return len(rt.Log) >= 3 })
}

func TestCorrectRoleAddressDoesNotTripForbiddenAddress(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	yueniang := scene.Agents[0]
	cleaned, ok := rt.cleanSpeakerText(yueniang, "五娘，你先说说今早怎么到瓶儿房里的。")
	if !ok {
		t.Fatal("expected 五娘 as 潘金莲 address not to be rejected")
	}
	if cleaned == "" {
		t.Fatal("expected cleaned text")
	}
	if _, ok := rt.cleanSpeakerText(yueniang, "瓶儿，五娘，你先说说。"); ok {
		t.Fatal("expected calling 李瓶儿 五娘 to be rejected")
	}
	jinlian := scene.Agents[1]
	if _, ok := rt.cleanSpeakerText(jinlian, "我早起不过是去六姐儿屋里串个门。"); !ok {
		t.Fatal("expected 六姐儿 as colloquial address not to be rejected")
	}
}

func TestModeratorNextTaskMentionImpliesCompletion(t *testing.T) {
	scene, err := LoadScene("scene_aes.xml")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})
	if !rt.mentionsNextTask("shift-rows", "这一块讲清楚了，接下来进入 MixColumns。") {
		t.Fatal("expected next task mention to be detected")
	}
	if !rt.isImplicitTaskCompletion("shift-rows", "这一块讲清楚了，接下来进入 MixColumns。") {
		t.Fatal("expected oral transition to imply task completion")
	}
	if !rt.isImplicitTaskCompletion("key-expansion", "好，这一块我们点到为止。") {
		t.Fatal("expected 点到为止 to imply task completion")
	}
	if rt.mentionsNextTask("shift-rows", "先回到眼前这一步，把行错开讲明白。") {
		t.Fatal("did not expect current-task text to mention next task")
	}
}

func TestParseSpeakOutputAcceptsStandaloneCtrlLine(t *testing.T) {
	raw := "CTRL\n{\"action\":\"speak\",\"reason\":\"收束\",\"reaction_window\":{\"action\":\"none\",\"max_turns\":0},\"task_status\":\"complete\",\"complete_task\":true}\n\nTEXT\n这一块先过掉，接下来看密钥扩展。"
	out := parseSpeakOutput(raw, SpeakOutput{Action: "silence"})
	if out.Action != "speak" {
		t.Fatalf("expected action speak, got %q", out.Action)
	}
	if normalizeTaskStatus(out) != "complete" {
		t.Fatalf("expected complete task status, got %q", out.TaskStatus)
	}
	if out.Text != "这一块先过掉，接下来看密钥扩展。" {
		t.Fatalf("unexpected text: %q", out.Text)
	}
}

func TestParseSpeakOutputStripsEmbeddedControlBlock(t *testing.T) {
	raw := "CTRL {\"action\":\"speak\",\"reason\":\"收束\",\"task_status\":\"complete\",\"complete_task\":true}\nTEXT\n先讲到这里。\n\nCTRL\n{\"action\":\"speak\"}\n\n不该播出。"
	out := parseSpeakOutput(raw, SpeakOutput{})
	if out.Text != "先讲到这里。" {
		t.Fatalf("expected embedded control text stripped, got %q", out.Text)
	}
}

func TestCleanXimenSelfReference(t *testing.T) {
	got := cleanXimenSelfReference("今日我就替老爷拿个主意：这门先关起来。")
	if strings.Contains(got, "替老爷") {
		t.Fatalf("expected ximen self-reference cleaned, got %q", got)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestJinPingMeiLongFakeRunKeepsRuntimeStateConsistent(t *testing.T) {
	scene, err := LoadScene("scene_jpm.xml")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scheduler.ThinkIntervalMS = 1
	scene.Scheduler.ThinkJitterMS = 0
	scene.Scheduler.SpeakerCooldownMS = 0
	scene.Scheduler.MaxConcurrentThinks = 4
	rt := NewRuntime(scene, Config{FastModel: "fast", SmartModel: "smart"}, fakeModel{})

	now := time.Now()
	for i := 0; i < 600; i++ {
		rt.Pump(now)
		now = now.Add(20 * time.Millisecond)
		time.Sleep(time.Millisecond)
		if rt.InFlightThinks < 0 {
			t.Fatalf("in-flight thinks went negative at step %d", i)
		}
		if len(rt.Intents) > len(scene.Agents) {
			t.Fatalf("too many pending intents at step %d: %d", i, len(rt.Intents))
		}
	}
	for i := 0; i < 100 && rt.InFlightThinks > 0; i++ {
		rt.Pump(now)
		now = now.Add(20 * time.Millisecond)
		time.Sleep(time.Millisecond)
	}

	if rt.InFlightThinks < 0 {
		t.Fatalf("expected non-negative in-flight thinks, got %d", rt.InFlightThinks)
	}
	if rt.InFlightSpeaks < 0 {
		t.Fatalf("expected non-negative in-flight speak gates, got %d", rt.InFlightSpeaks)
	}
	for id, state := range rt.AgentStates {
		if state == nil {
			t.Fatalf("missing agent state for %s", id)
		}
		if state.Mode == AgentAwaitingArbiter && state.PendingSpeakIntent == nil && rt.InFlightSpeaks == 0 {
			t.Fatalf("%s awaiting arbiter without pending intent or in-flight speak gate", id)
		}
	}
}
