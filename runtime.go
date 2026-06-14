package main

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type Event struct {
	ID      int
	Tick    int
	Speaker string
	Kind    string
	Text    string
}

type PrivateEvent struct {
	Tick       int
	AgentID    string
	Agent      string
	TaskID     string
	ActionType string
	Reason     string
	Text       string
}

type Thought struct {
	AgentID              string
	Summary              string
	MemoryHit            *Memory
	TaskID               string
	ReadyAt              int
	StartedAt            time.Time
	CompletedAt          time.Time
	ThinkSnapshotEventID int
	Stale                bool
	Output               ThinkOutput
	Raw                  string
	Error                string
}

type Intent struct {
	AgentID          string
	Kind             string
	Priority         float64
	Text             string
	TaskID           string
	Reason           string
	TaskStatus       string
	CompleteTask     bool
	Reaction         ReactionOutput
	CandidateCount   int
	DelayNextThinkMS int
	YieldFloorMS     int
	StayOnTask       bool
	ShiftFocus       bool
}

type SpeakGateResult struct {
	AgentID       string
	Thought       Thought
	Intent        Intent
	OK            bool
	NoteOnly      bool
	ReactionEpoch int
}

type ReactionWindow struct {
	Open         bool
	TaskID       string
	OwnerAgentID string
	Epoch        int
	MaxTurns     int
	UsedTurns    int
	MaxSilence   int
	SilenceCount int
}

type AgentMode string

const (
	AgentListening       AgentMode = "listening"
	AgentThinking        AgentMode = "thinking"
	AgentSpeakGate       AgentMode = "speak_gate"
	AgentAwaitingArbiter AgentMode = "awaiting_arbiter"
	AgentCooldown        AgentMode = "cooldown"
	AgentError           AgentMode = "error"
)

type AgentState struct {
	AgentID              string
	Mode                 AgentMode
	LastThinkAt          time.Time
	NextThinkDueAt       time.Time
	ThinkSnapshotEventID int
	LastObservedEventID  int
	LastSpeakAt          time.Time
	CooldownUntil        time.Time
	SpeakBlockedUntil    time.Time
	PendingThought       *Thought
	PendingSpeakIntent   *Intent
	LastError            string
	ThinkHistory         []string
}

type Runtime struct {
	mu                sync.Mutex
	Scene             *Scene
	Config            Config
	Model             ModelClient
	Tick              int
	Log               []Event
	PrivateEvents     []PrivateEvent
	Trace             []string
	Thoughts          map[string]Thought
	AgentStates       map[string]*AgentState
	Intents           []Intent
	NextEventID       int
	ThinkResults      chan Thought
	SpeakResults      chan SpeakGateResult
	InFlightThinks    int
	InFlightSpeaks    int
	Done              bool
	LastTaskID        string
	Reaction          ReactionWindow
	NextReactionEpoch int
	spokenMemory      map[string]bool
	recentMemTexts    map[string]map[string]bool
	publicTurns       map[string]int
	stayTurns         map[string]int
	Streaming         map[string]string
	Logger            *RunLogger
	Timeline          *TimelineLogger
	RawResponses      *RawResponseLogger
}

func NewRuntime(scene *Scene, cfg Config, model ModelClient, loggers ...*RunLogger) *Runtime {
	rt := &Runtime{
		Scene:          scene,
		Config:         cfg,
		Model:          model,
		Thoughts:       map[string]Thought{},
		AgentStates:    map[string]*AgentState{},
		ThinkResults:   make(chan Thought, len(scene.Agents)*2),
		SpeakResults:   make(chan SpeakGateResult, len(scene.Agents)*2),
		spokenMemory:   map[string]bool{},
		recentMemTexts: map[string]map[string]bool{},
		publicTurns:    map[string]int{},
		stayTurns:      map[string]int{},
		Streaming:      map[string]string{},
	}
	if len(loggers) > 0 {
		rt.Logger = loggers[0]
	}
	for _, agent := range scene.Agents {
		rt.AgentStates[agent.ID] = &AgentState{
			AgentID:             agent.ID,
			Mode:                AgentListening,
			LastObservedEventID: 0,
		}
	}
	rt.appendPublicEvent("Scene", "system", scene.Setting)
	if len(scene.Tasks) == 0 {
		rt.appendPublicEvent("Scene", "system", "这个场景没有显式任务，将以记忆驱动的闲聊节奏运行。")
	} else {
		taskWord := defaultTaskWord(scene)
		if scene.TaskPolicy == TaskPolicyLoose {
			rt.appendPublicEvent("Scene", "system", fmt.Sprintf("共识关切：%d 个%s会影响场内反应，但不要求逐项打勾。", len(scene.Tasks), taskWord))
		} else {
			rt.appendPublicEvent("Scene", "system", fmt.Sprintf("共识事项：%d 个%s需要推进。", len(scene.Tasks), taskWord))
		}
	}
	rt.trace("init scene=%s agents=%d tasks=%d fast=%s smart=%s", scene.ID, len(scene.Agents), len(scene.Tasks), cfg.FastModel, cfg.SmartModel)
	rt.logEvent("runtime.init", map[string]any{
		"scene":                 scene.ID,
		"agents":                len(scene.Agents),
		"tasks":                 len(scene.Tasks),
		"task_policy":           scene.TaskPolicy,
		"fast_model":            cfg.FastModel,
		"smart_model":           cfg.SmartModel,
		"proxy":                 redactProxy(cfg.ProxyURL),
		"think_interval_ms":     scene.Scheduler.ThinkIntervalMS,
		"think_jitter_ms":       scene.Scheduler.ThinkJitterMS,
		"max_concurrent_thinks": scene.Scheduler.MaxConcurrentThinks,
		"speaker_cooldown_ms":   scene.Scheduler.SpeakerCooldownMS,
	})
	return rt
}

func (rt *Runtime) WithTimeline(logger *TimelineLogger) *Runtime {
	rt.Timeline = logger
	if logger != nil {
		logger.Line("scene: %s / %s", rt.Scene.Title, rt.Scene.Topic)
		for _, event := range rt.Log {
			logger.Line("%s: %s", event.Speaker, event.Text)
		}
	}
	return rt
}

func (rt *Runtime) WithRawResponses(logger *RawResponseLogger) *Runtime {
	rt.RawResponses = logger
	return rt
}

func (rt *Runtime) applyChosenIntent(chosen Intent, source string) {
	agent := rt.agentByID(chosen.AgentID)
	name := chosen.AgentID
	if agent != nil {
		name = agent.Name
	}
	rt.trace("arbiter chose agent=%s kind=%s priority=%.2f reason=%s candidates=%d", name, chosen.Kind, chosen.Priority, chosen.Reason, chosen.CandidateCount)
	rt.logEvent("arbiter.chosen", map[string]any{
		"tick":          rt.Tick,
		"agent_id":      chosen.AgentID,
		"agent":         name,
		"kind":          chosen.Kind,
		"priority":      chosen.Priority,
		"task_id":       chosen.TaskID,
		"reason":        chosen.Reason,
		"task_status":   chosen.TaskStatus,
		"complete_task": chosen.CompleteTask,
		"candidates":    chosen.CandidateCount,
		"source":        source,
		"stay_on_task":  chosen.StayOnTask,
		"shift_focus":   chosen.ShiftFocus,
	})
	if rt.Scene.IsPrivateAction(chosen.Kind) {
		rt.appendPrivateEvent(chosen.AgentID, name, chosen.Kind, chosen.TaskID, chosen.Reason, chosen.Text)
		rt.markAgentSpoke(chosen, false)
		return
	}
	rt.appendPublicEvent(name, chosen.Kind, chosen.Text)
	rt.markAgentSpoke(chosen, true)
	rt.recordPublicTurn(chosen)
	if chosen.TaskID != "" && chosen.CompleteTask {
		rt.completeTask(chosen.TaskID)
		rt.LastTaskID = chosen.TaskID
		rt.trace("task completed task=%s reason=%s source=%s", chosen.TaskID, chosen.Reason, source)
		rt.logEvent("task.completed", map[string]any{
			"tick":        rt.Tick,
			"task_id":     chosen.TaskID,
			"agent_id":    chosen.AgentID,
			"agent":       name,
			"reason":      chosen.Reason,
			"source":      source,
			"task_status": chosen.TaskStatus,
		})
	} else if chosen.TaskID != "" && chosen.ShiftFocus && rt.Scene.TaskPolicy == TaskPolicyLoose {
		rt.shiftTask(chosen.TaskID)
		rt.LastTaskID = ""
		rt.trace("task shifted task=%s reason=%s source=%s", chosen.TaskID, chosen.Reason, source)
		rt.logEvent("task.shifted", map[string]any{
			"tick":     rt.Tick,
			"task_id":  chosen.TaskID,
			"agent_id": chosen.AgentID,
			"agent":    name,
			"reason":   chosen.Reason,
			"source":   source,
		})
	} else if chosen.TaskID != "" && chosen.StayOnTask {
		rt.stayTurns[chosen.TaskID]++
	}
	if chosen.Reason == "memory-trigger" {
		thought := rt.Thoughts[chosen.AgentID]
		if thought.MemoryHit != nil {
			rt.spokenMemory[memoryKey(chosen.AgentID, thought.TaskID, *thought.MemoryHit)] = true
		}
	}
	if chosen.DelayNextThinkMS > 0 {
		if st := rt.AgentStates[chosen.AgentID]; st != nil {
			st.NextThinkDueAt = time.Now().Add(time.Duration(chosen.DelayNextThinkMS) * time.Millisecond)
			rt.trace("agent %s next think delayed by %dms", name, chosen.DelayNextThinkMS)
		}
	}
	rt.applyReactionAfterSpeech(chosen)
	rt.Done = rt.shouldFinishAfterTasks()
	if rt.Done && !rt.Reaction.Open {
		rt.trace("scene done after chosen intent")
		rt.appendPublicEvent("Scene", "system", "场景任务完成，runtime 可以关闭。")
	}
}

func (rt *Runtime) Pump(now time.Time) {
	if rt.Done {
		return
	}
	rt.Tick++
	rt.collectCompletedThinks()
	rt.collectCompletedSpeakGates()
	rt.createSpeakCandidates()
	rt.arbitratePendingIntents()
	rt.createNoteCandidates()
	rt.scheduleDueThinks(now)
}

func (rt *Runtime) collectCompletedThinks() {
	for {
		select {
		case thought := <-rt.ThinkResults:
			rt.InFlightThinks--
			if rt.InFlightThinks < 0 {
				rt.InFlightThinks = 0
			}
			rt.Thoughts[thought.AgentID] = thought
			rt.recordPendingThought(thought.AgentID, thought)
			state := rt.ensureAgentState(thought.AgentID)
			if thought.Error == "" {
				if thought.Summary != "" {
					state.ThinkHistory = append(state.ThinkHistory, thought.Summary)
					if len(state.ThinkHistory) > 5 {
						state.ThinkHistory = state.ThinkHistory[len(state.ThinkHistory)-5:]
					}
				}
				if state.Mode == AgentThinking {
					state.Mode = AgentListening
				}
			}
			rt.trace("agent %s async thought ready snapshot=%d summary=%q", thought.AgentID, thought.ThinkSnapshotEventID, truncate(thought.Summary, 46))
			rt.logEvent("agent.think_result_collected", map[string]any{
				"tick":              rt.Tick,
				"agent_id":          thought.AgentID,
				"snapshot_event_id": thought.ThinkSnapshotEventID,
				"latest_event_id":   rt.latestEventID(),
				"in_flight":         rt.InFlightThinks,
				"stale":             thought.ThinkSnapshotEventID < rt.latestEventID(),
			})
		default:
			return
		}
	}
}

func (rt *Runtime) createSpeakCandidates() {
	for _, agent := range rt.eligibleSpeakAgents() {
		if rt.isNoteOnlyCandidate(agent) {
			continue
		}
		state := rt.ensureAgentState(agent.ID)
		if state.PendingThought == nil || state.PendingSpeakIntent != nil {
			continue
		}
		if state.Mode == AgentThinking || state.Mode == AgentSpeakGate || state.Mode == AgentAwaitingArbiter {
			continue
		}
		if rt.agentSpeakBlocked(agent, state, time.Now()) {
			continue
		}
		thought := *state.PendingThought
		if rt.thoughtStaleForSpeech(agent, thought) {
			state.PendingThought = nil
			rt.timelineLine("%s speak gate cut: thought stale for current task", agent.Name)
			rt.logEvent("agent.think_stale", map[string]any{
				"tick":              rt.Tick,
				"agent_id":          agent.ID,
				"task_id":           thought.TaskID,
				"focus_task":        taskID(rt.focusTask()),
				"snapshot_event_id": thought.ThinkSnapshotEventID,
				"latest_event_id":   rt.latestEventID(),
			})
			continue
		}
		rt.startSpeakGateAsync(agent, thought, false)
	}
}

func (rt *Runtime) createNoteCandidates() {
	for _, agent := range rt.eligibleSpeakAgents() {
		if !rt.isNoteOnlyCandidate(agent) {
			continue
		}
		state := rt.ensureAgentState(agent.ID)
		if state.PendingThought == nil || state.PendingSpeakIntent != nil {
			continue
		}
		if state.Mode == AgentThinking || state.Mode == AgentSpeakGate || state.Mode == AgentAwaitingArbiter {
			continue
		}
		if rt.agentSpeakBlocked(agent, state, time.Now()) {
			continue
		}
		thought := *state.PendingThought
		if rt.thoughtStaleForSpeech(agent, thought) {
			state.PendingThought = nil
			rt.timelineLine("%s note cut: thought stale for current task", agent.Name)
			continue
		}
		rt.startSpeakGateAsync(agent, thought, true)
	}
}

func (rt *Runtime) arbitratePendingIntents() {
	if len(rt.Intents) == 0 {
		return
	}
	for i := range rt.Intents {
		rt.Intents[i].Priority = rt.scoreIntentForArbitration(rt.Intents[i])
	}
	sort.SliceStable(rt.Intents, func(i, j int) bool {
		return rt.Intents[i].Priority > rt.Intents[j].Priority
	})
	chosen := rt.Intents[0]
	chosen.CandidateCount = len(rt.Intents)
	for _, intent := range rt.Intents[1:] {
		state := rt.ensureAgentState(intent.AgentID)
		state.PendingSpeakIntent = nil
		if state.Mode == AgentAwaitingArbiter {
			state.Mode = AgentListening
		}
	}
	rt.Intents = rt.Intents[:0]
	rt.applyChosenIntent(chosen, "async")
}

func (rt *Runtime) scoreIntentForArbitration(intent Intent) float64 {
	agent := rt.agentByID(intent.AgentID)
	if agent == nil || agent.Moderator || rt.Scene.IsPrivateAction(intent.Kind) {
		return intent.Priority
	}
	score := intent.Priority
	if rt.recentPublicAddressed(agent) {
		score += 0.35
	}
	intent.Priority = score
	return rt.applyRepeatPenalty(intent)
}

func (rt *Runtime) scheduleDueThinks(now time.Time) {
	limit := rt.Scene.Scheduler.MaxConcurrentThinks
	if limit < 1 {
		limit = 1
	}
	for _, agent := range rt.eligibleThinkAgents() {
		if rt.InFlightThinks >= limit {
			return
		}
		state := rt.ensureAgentState(agent.ID)
		if state.Mode == AgentThinking || state.Mode == AgentSpeakGate || state.Mode == AgentAwaitingArbiter {
			continue
		}
		if state.PendingThought != nil || state.PendingSpeakIntent != nil {
			continue
		}
		if !state.CooldownUntil.IsZero() && now.Before(state.CooldownUntil) {
			continue
		}
		if state.NextThinkDueAt.IsZero() {
			state.NextThinkDueAt = now
		}
		if now.Before(state.NextThinkDueAt) {
			continue
		}
		if state.ThinkSnapshotEventID == rt.latestEventID() {
			continue
		}
		rt.startAsyncThink(agent, now)
	}
}

func (rt *Runtime) startSpeakGateAsync(agent *Agent, thought Thought, noteOnly bool) {
	rt.beginSpeakGate(agent, thought)
	rt.InFlightSpeaks++
	reactionEpoch := rt.Reaction.Epoch
	go func() {
		intent, ok := rt.runSpeakGate(agent, thought)
		rt.SpeakResults <- SpeakGateResult{
			AgentID:       agent.ID,
			Thought:       thought,
			Intent:        intent,
			OK:            ok,
			NoteOnly:      noteOnly,
			ReactionEpoch: reactionEpoch,
		}
	}()
}

func (rt *Runtime) collectCompletedSpeakGates() {
	for {
		select {
		case result := <-rt.SpeakResults:
			rt.finishSpeakGate(result)
		default:
			return
		}
	}
}

func (rt *Runtime) finishSpeakGate(result SpeakGateResult) {
	rt.InFlightSpeaks--
	if rt.InFlightSpeaks < 0 {
		rt.InFlightSpeaks = 0
	}
	state := rt.ensureAgentState(result.AgentID)
	state.PendingThought = nil
	if !result.OK {
		state.PendingSpeakIntent = nil
		if state.Mode == AgentSpeakGate || state.Mode == AgentAwaitingArbiter {
			state.Mode = AgentListening
		}
		return
	}
	if !rt.speakGateResultStillValid(result) {
		state.PendingSpeakIntent = nil
		state.Mode = AgentListening
		return
	}
	if result.NoteOnly {
		rt.applyChosenIntent(result.Intent, "note_async")
		state.PendingSpeakIntent = nil
		if state.Mode == AgentAwaitingArbiter {
			state.Mode = AgentCooldown
		}
		return
	}
	if agent := rt.agentByID(result.AgentID); agent != nil {
		rt.timelineLine("%s speak gate passed: %s", agent.Name, truncate(firstNonEmpty(result.Intent.Reason, result.Intent.Kind), 60))
	}
	state.PendingSpeakIntent = &result.Intent
	state.Mode = AgentAwaitingArbiter
	rt.Intents = append(rt.Intents, result.Intent)
	rt.logEvent("agent.speak_candidate_created", map[string]any{
		"tick":              rt.Tick,
		"agent_id":          result.AgentID,
		"kind":              result.Intent.Kind,
		"priority":          result.Intent.Priority,
		"reason":            result.Intent.Reason,
		"snapshot_event_id": result.Thought.ThinkSnapshotEventID,
		"latest_event_id":   rt.latestEventID(),
	})
}

func (rt *Runtime) speakGateResultStillValid(result SpeakGateResult) bool {
	agent := rt.agentByID(result.AgentID)
	if agent == nil {
		return false
	}
	if result.Thought.ThinkSnapshotEventID > rt.latestEventID() {
		rt.logDroppedSpeakGate(agent, result, "future_snapshot")
		return false
	}
	if agent.TaskAuthority && result.Intent.TaskID != "" {
		task := rt.focusTask()
		if task == nil || task.ID != result.Intent.TaskID {
			rt.logDroppedSpeakGate(agent, result, "moderator_task_expired")
			return false
		}
	}
	if result.NoteOnly || agent.Moderator || rt.Scene.IsPrivateAction(result.Intent.Kind) || (agent.ID == "ximen" && result.Intent.TaskID == "ximen-decides") {
		return true
	}
	if !rt.Reaction.Open || rt.Reaction.Epoch != result.ReactionEpoch || !rt.reactionTargets(agent) || rt.Reaction.TaskID != result.Thought.TaskID {
		rt.logDroppedSpeakGate(agent, result, "reaction_expired")
		return false
	}
	return true
}

func (rt *Runtime) logDroppedSpeakGate(agent *Agent, result SpeakGateResult, reason string) {
	rt.timelineLine("%s speak gate cut: %s", agent.Name, reason)
	rt.logEvent("agent.speak_gate_dropped", map[string]any{
		"tick":              rt.Tick,
		"agent_id":          result.AgentID,
		"agent":             agent.Name,
		"reason":            reason,
		"task_id":           result.Intent.TaskID,
		"thought_task_id":   result.Thought.TaskID,
		"snapshot_event_id": result.Thought.ThinkSnapshotEventID,
		"latest_event_id":   rt.latestEventID(),
		"reaction_epoch":    result.ReactionEpoch,
		"current_epoch":     rt.Reaction.Epoch,
	})
}

func (rt *Runtime) eligibleThinkAgents() []*Agent {
	if len(rt.Scene.Scheduler.StartAgents) == 0 || rt.latestEventID() > 2 {
		return rt.Scene.Agents
	}
	allowed := map[string]bool{}
	for _, id := range rt.Scene.Scheduler.StartAgents {
		allowed[id] = true
	}
	agents := make([]*Agent, 0, len(rt.Scene.Agents))
	for _, agent := range rt.Scene.Agents {
		if allowed[agent.ID] {
			agents = append(agents, agent)
		}
	}
	if len(agents) == 0 {
		return rt.Scene.Agents
	}
	return agents
}

func (rt *Runtime) eligibleSpeakAgents() []*Agent {
	return rt.Scene.Agents
}

func (rt *Runtime) isNoteOnlyCandidate(agent *Agent) bool {
	if agent.Moderator {
		return false
	}
	return !rt.Reaction.Open
}

func (rt *Runtime) reactionTargets(agent *Agent) bool {
	if !rt.Reaction.Open {
		return false
	}
	targetRoles := rt.Scene.Reaction.TargetRoles
	if len(targetRoles) == 0 {
		return false
	}
	for _, r := range targetRoles {
		if agent.Role == r {
			return true
		}
	}
	return false
}

func (rt *Runtime) thoughtStaleForSpeech(agent *Agent, thought Thought) bool {
	if !agent.TaskAuthority || thought.TaskID == "" {
		return false
	}
	if thought.TaskID == rt.LastTaskID {
		return false
	}
	task := rt.focusTask()
	if task == nil {
		return true
	}
	return task.ID != thought.TaskID
}

func (rt *Runtime) startAsyncThink(agent *Agent, now time.Time) {
	state := rt.ensureAgentState(agent.ID)
	state.NextThinkDueAt = nextThinkDue(now, rt.Scene.Scheduler, stableAgentOffset(agent.ID, rt.Scene.Scheduler.ThinkJitterMS))
	rt.InFlightThinks++
	rt.setAgentMode(agent.ID, AgentThinking, map[string]any{
		"snapshot_event_id": rt.latestEventID(),
		"scheduled":         true,
	})
	rt.logEvent("agent.think_scheduled", map[string]any{
		"tick":              rt.Tick,
		"agent_id":          agent.ID,
		"next_think_due_at": state.NextThinkDueAt.Format(time.RFC3339Nano),
		"in_flight":         rt.InFlightThinks,
	})
	historyCopy := make([]string, len(state.ThinkHistory))
	copy(historyCopy, state.ThinkHistory)
	go func() {
		rt.ThinkResults <- rt.think(agent, historyCopy)
	}()
}

func (rt *Runtime) think(agent *Agent, thinkHistory []string) Thought {
	start := time.Now()
	snapshotEventID := rt.latestEventID()
	rt.setAgentMode(agent.ID, AgentThinking, map[string]any{
		"snapshot_event_id": snapshotEventID,
	})
	task := rt.focusTask()
	memories := rt.retrieveMemories(agent, task, 4)
	var hit *Memory
	if len(memories) > 0 {
		hit = &memories[0]
	}
	summary := "继续观察公共空间，暂时没有强触发。"
	taskID := ""
	if task != nil {
		taskID = task.ID
		if agent.Moderator {
			if rt.Scene.TaskPolicy == TaskPolicyLoose {
				summary = "留意场内关切：" + task.Text
			} else {
				summary = "需要推进共识事项：" + task.Text
			}
		} else if hit != nil {
			summary = fmt.Sprintf("当前事项触发了记忆：%s", hit.Text)
		} else {
			if rt.Scene.TaskPolicy == TaskPolicyLoose {
				summary = "被场内关切牵动：" + task.Text
			} else {
				summary = "跟随主持推进：" + task.Text
			}
		}
	}

	fallback := ThinkOutput{
		Summary:      summary,
		ShouldReact:  hit != nil,
		ReactionKind: "aside",
		Urgency:      0.4,
	}
	if hit != nil {
		fallback.MemoryText = hit.Text
		fallback.Urgency = hit.Salience
	}
	if (agent.Moderator || (agent.ID == "ximen" && taskID == "ximen-decides")) && task != nil && !rt.Reaction.Open {
		fallback.ShouldReact = true
		fallback.ReactionKind = "initiate"
		fallback.Urgency = 1
		fallback.TeachingFocus = task.Text
	}
	rt.logEvent("agent.think_start", map[string]any{
		"tick":              rt.Tick,
		"agent_id":          agent.ID,
		"agent":             agent.Name,
		"role":              agent.Role,
		"model":             rt.Config.SmartModel,
		"task_id":           taskID,
		"reaction_open":     rt.Reaction.Open,
		"memory_hits":       len(memories),
		"snapshot_event_id": snapshotEventID,
	})

	if rt.Model == nil {
		thought := Thought{AgentID: agent.ID, Summary: fallback.Summary, MemoryHit: hit, TaskID: taskID, ReadyAt: rt.Tick, StartedAt: start, CompletedAt: time.Now(), ThinkSnapshotEventID: snapshotEventID, Output: fallback, Raw: formatThinkOutput(fallback)}
		rt.logThoughtDone(agent, thought, start, true)
		return thought
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	raw, err := rt.Model.Complete(ctx, ModelRequest{
		Model:           rt.Config.SmartModel,
		System:          "你是多角色 RP runtime 的私有思考模型。关闭内置推理后，直接输出短 JSON。",
		User:            buildThinkPrompt(rt.Scene, agent, task, rt.Log, memories, rt.Reaction, thinkHistory, rt.taskPubliclyIntroduced(task)),
		Temperature:     0.7,
		MaxTokens:       700,
		DisableThinking: true,
	})
	if err != nil {
		thought := Thought{AgentID: agent.ID, Summary: fallback.Summary, MemoryHit: hit, TaskID: taskID, ReadyAt: rt.Tick, StartedAt: start, CompletedAt: time.Now(), ThinkSnapshotEventID: snapshotEventID, Output: fallback, Raw: formatThinkOutput(fallback), Error: err.Error()}
		rt.logThoughtDone(agent, thought, start, true)
		return thought
	}
	rt.saveRawResponse(agent, "think", taskID, rt.Config.SmartModel, raw)
	out := parseJSON(raw, fallback)
	if out.Summary == "" {
		out.Summary = fallback.Summary
	}
	thought := Thought{AgentID: agent.ID, Summary: out.Summary, MemoryHit: hit, TaskID: taskID, ReadyAt: rt.Tick, StartedAt: start, CompletedAt: time.Now(), ThinkSnapshotEventID: snapshotEventID, Output: out, Raw: raw}
	rt.logThoughtDone(agent, thought, start, false)
	return thought
}

func (rt *Runtime) beginSpeakGate(agent *Agent, thought Thought) {
	rt.setAgentMode(agent.ID, AgentSpeakGate, map[string]any{
		"think_snapshot_event_id": thought.ThinkSnapshotEventID,
		"latest_event_id":         rt.latestEventID(),
	})
}

func (rt *Runtime) runSpeakGate(agent *Agent, thought Thought) (Intent, bool) {
	start := time.Now()
	if agent.Moderator && rt.Reaction.Open {
		rt.timelineLine("%s speak gate cut: moderator waits during reaction window", agent.Name)
		rt.logEvent("agent.speak_gate_skipped", map[string]any{
			"tick":     rt.Tick,
			"agent_id": agent.ID,
			"agent":    agent.Name,
			"reason":   "moderator_reaction_window",
		})
		rt.setAgentMode(agent.ID, AgentListening, map[string]any{"reason": "moderator_reaction_window"})
		return Intent{}, false
	}
	if thought.MemoryHit != nil {
		key := memoryKey(agent.ID, thought.TaskID, *thought.MemoryHit)
		if rt.spokenMemory[key] {
			rt.timelineLine("%s speak gate cut: memory already used", agent.Name)
			rt.logEvent("agent.speak_gate_skipped", map[string]any{
				"tick":     rt.Tick,
				"agent_id": agent.ID,
				"agent":    agent.Name,
				"reason":   "memory_already_spoken",
				"task_id":  thought.TaskID,
			})
			rt.setAgentMode(agent.ID, AgentListening, map[string]any{"reason": "memory_already_spoken"})
			return Intent{}, false
		}
	}

	task := rt.focusTask()
	fallback := SpeakOutput{
		ShouldSpeak: thought.Output.ShouldReact,
		Priority:    thought.Output.Urgency,
		Kind:        defaultSpeechKind(agent),
		Reason:      "fallback",
	}
	canInitiateTaskSpeech := agent.Moderator || (agent.ID == "ximen" && thought.TaskID == "ximen-decides")
	if canInitiateTaskSpeech && thought.TaskID != "" && !rt.Reaction.Open {
		fallback.ShouldSpeak = true
		fallback.Priority = 1
		fallback.Kind = "initiate"
		fallback.Text = moderatorFallbackText(task, thought.Output)
		fallback.Reason = "role-duty"
		if rt.Scene.Reaction.Enabled {
			fallback.Reaction = ReactionOutput{Action: "open", MaxTurns: rt.Scene.Reaction.DefaultMaxTurns}
		}
	}
	fallback.Kind = defaultSpeechKind(agent)
	rt.logEvent("agent.speak_gate_start", map[string]any{
		"tick":          rt.Tick,
		"agent_id":      agent.ID,
		"agent":         agent.Name,
		"role":          agent.Role,
		"model":         rt.Config.FastModel,
		"task_id":       thought.TaskID,
		"reaction_open": rt.Reaction.Open,
		"think_error":   thought.Error != "",
	})

	if rt.Model != nil {
		var activeStates []string
		for _, a := range rt.Scene.Agents {
			if a.ID == agent.ID {
				continue
			}
			otherState := rt.ensureAgentState(a.ID)
			activeStates = append(activeStates, fmt.Sprintf("%s(%s)", a.Name, translateMode(otherState.Mode)))
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		streamKey := agent.ID + ":speak"
		rt.setStream(streamKey, "")
		raw, err := rt.Model.CompleteStream(ctx, ModelRequest{
			Model:           rt.Config.FastModel,
			System:          "你是 RP runtime 的角色发言模型。先输出控制头，再输出角色台词。",
			User:            buildSpeakPrompt(rt.Scene, agent, task, thought.Output, rt.Log, rt.Reaction, activeStates, rt.taskPubliclyIntroduced(task), rt.publicTurnsFor(agent.ID, thought.TaskID), rt.publicTurnsInTask(thought.TaskID)),
			Temperature:     0.8,
			MaxTokens:       600,
			DisableThinking: true,
		}, func(delta string) {
			rt.appendStream(streamKey, delta)
		})
		if err == nil {
			rt.saveRawResponse(agent, "speak", thought.TaskID, rt.Config.FastModel, raw)
			fallback = parseSpeakOutput(raw, fallback)
		}
		rt.clearStream(streamKey)
	}
	fallback.Reason = shortReason(fallback.Reason)
	fallback.Action = strings.ToLower(strings.TrimSpace(fallback.Action))
	if strings.TrimSpace(fallback.Text) != "" {
		cleanText, textOK := rt.cleanSpeakerText(agent, fallback.Text)
		if !textOK {
			rt.timelineLine("%s speak gate cut: identity mismatch", agent.Name)
			rt.observeReactionSilence(agent, "identity_mismatch")
			rt.logEvent("agent.speak_gate_done", map[string]any{
				"tick":         rt.Tick,
				"agent_id":     agent.ID,
				"agent":        agent.Name,
				"should_speak": false,
				"reason":       "identity_mismatch",
				"duration_ms":  time.Since(start).Milliseconds(),
			})
			rt.setAgentMode(agent.ID, AgentListening, map[string]any{"reason": "identity_mismatch"})
			return Intent{}, false
		}
		fallback.Text = cleanText
	}
	if agent.ID == "ximen" {
		fallback.Text = cleanXimenSelfReference(fallback.Text)
	}
	if fallback.Action == "speak" || rt.Scene.IsPrivateAction(fallback.Action) {
		fallback.ShouldSpeak = true
	}
	if fallback.Action == "silence" {
		fallback.ShouldSpeak = false
	}
	if rt.Scene.IsPrivateAction(fallback.Action) {
		fallback.Kind = fallback.Action
	}
	if canInitiateTaskSpeech && fallback.Action == "speak" && normalizeTaskStatus(fallback) != "complete" && !fallback.CompleteTask && rt.isImplicitTaskCompletion(thought.TaskID, fallback.Text) {
		fallback.TaskStatus = "complete"
		fallback.CompleteTask = true
		fallback.StayOnTask = false
		fallback.Reaction = ReactionOutput{Action: "none", MaxTurns: 0}
		fallback.ReactionAlias = ReactionOutput{}
		if fallback.Reason == "" || fallback.Reason == "role-duty" {
			fallback.Reason = "口头收束"
		}
	}
	if thought.TaskID == "ximen-decides" && agent.ID != "ximen" {
		fallback.TaskStatus = "continue"
		fallback.CompleteTask = false
		fallback.StayOnTask = false
		fallback.Reaction = ReactionOutput{Action: "none", MaxTurns: 0}
		fallback.ReactionAlias = ReactionOutput{}
	}
	if agent.ID == "ximen" && thought.TaskID != "ximen-decides" {
		fallback.TaskStatus = "continue"
		fallback.CompleteTask = false
	}
	if agent.ID == "ximen" && thought.TaskID == "ximen-decides" && ximenFinalLineRegresses(fallback.Text) {
		fallback.TaskStatus = "continue"
		fallback.CompleteTask = false
		fallback.StayOnTask = false
		fallback.Reaction = ReactionOutput{Action: "none", MaxTurns: 0}
		fallback.ReactionAlias = ReactionOutput{}
	}
	if agent.TaskAuthority && fallback.StayOnTask && rt.stayTurnsFor(thought.TaskID) >= 2 {
		fallback.StayOnTask = false
	}
	if agent.TaskAuthority && fallback.StayOnTask && !hasExplicitReactionAction(fallback) {
		fallback.Reaction = ReactionOutput{Action: "none"}
	}
	if canInitiateTaskSpeech && thought.TaskID != "" && !rt.Reaction.Open && rt.Scene.Reaction.Enabled && !fallback.StayOnTask && !hasExplicitReactionAction(fallback) {
		fallback.Reaction = ReactionOutput{Action: "open", MaxTurns: rt.Scene.Reaction.DefaultMaxTurns}
	}

	if !fallback.ShouldSpeak || strings.TrimSpace(fallback.Text) == "" {
		rt.timelineLine("%s speak gate cut: %s", agent.Name, firstNonEmpty(fallback.Reason, "no speech"))
		rt.observeReactionSilence(agent, fallback.Reason)
		rt.logEvent("agent.speak_gate_done", map[string]any{
			"tick":         rt.Tick,
			"agent_id":     agent.ID,
			"agent":        agent.Name,
			"should_speak": false,
			"reason":       fallback.Reason,
			"duration_ms":  time.Since(start).Milliseconds(),
		})
		rt.setAgentMode(agent.ID, AgentListening, map[string]any{"reason": fallback.Reason})
		return Intent{}, false
	}
	if canInitiateTaskSpeech && fallback.Action == "speak" && !fallback.CompleteTask && normalizeTaskStatus(fallback) != "complete" && !fallback.StayOnTask && rt.recentSpeakerRepeat(agent.ID, fallback.Text, 12) {
		rt.timelineLine("%s speak gate cut: repeated moderator line", agent.Name)
		rt.logEvent("agent.speak_gate_done", map[string]any{
			"tick":         rt.Tick,
			"agent_id":     agent.ID,
			"agent":        agent.Name,
			"should_speak": false,
			"reason":       "repeat_line",
			"duration_ms":  time.Since(start).Milliseconds(),
		})
		rt.setAgentMode(agent.ID, AgentListening, map[string]any{"reason": "repeat_line"})
		return Intent{}, false
	}
	if canInitiateTaskSpeech && thought.TaskID != "" && !rt.Reaction.Open {
		fallback.Priority += 1
	}
	taskStatus := normalizeTaskStatus(fallback)
	intent := Intent{
		AgentID:          agent.ID,
		Kind:             fallback.Kind,
		Priority:         fallback.Priority,
		TaskID:           taskIDForIntent(agent, thought),
		Reason:           fallback.Reason,
		TaskStatus:       taskStatus,
		CompleteTask:     agent.TaskAuthority && taskStatus == "complete",
		Text:             strings.TrimSpace(fallback.Text),
		Reaction:         normalizeReactionOutput(fallback),
		DelayNextThinkMS: fallback.DelayNextThinkMS,
		YieldFloorMS:     fallback.YieldFloorMS,
		StayOnTask:       agent.TaskAuthority && fallback.StayOnTask,
		ShiftFocus:       agent.TaskAuthority && fallback.ShiftFocus,
	}
	if intent.TaskID == "" && intent.Reaction.Action == "open" {
		intent.Reaction.Action = "none"
	}
	if !agent.Moderator && !rt.Scene.IsPrivateAction(intent.Kind) {
		intent.Priority = applyPublicTurnDebt(intent.Priority, rt.publicTurnsFor(agent.ID, thought.TaskID))
	}
	rt.logEvent("agent.speak_gate_done", map[string]any{
		"tick":          rt.Tick,
		"agent_id":      agent.ID,
		"agent":         agent.Name,
		"should_speak":  true,
		"kind":          intent.Kind,
		"priority":      intent.Priority,
		"task_id":       intent.TaskID,
		"reason":        intent.Reason,
		"task_status":   intent.TaskStatus,
		"complete_task": intent.CompleteTask,
		"reaction":      intent.Reaction.Action,
		"max_turns":     intent.Reaction.MaxTurns,
		"stay_on_task":  intent.StayOnTask,
		"chars":         len([]rune(intent.Text)),
		"duration_ms":   time.Since(start).Milliseconds(),
	})
	rt.setAgentMode(agent.ID, AgentAwaitingArbiter, map[string]any{
		"priority": intent.Priority,
		"kind":     intent.Kind,
	})
	return intent, true
}

func (rt *Runtime) speakGate(agent *Agent, thought Thought) (Intent, bool) {
	rt.beginSpeakGate(agent, thought)
	return rt.runSpeakGate(agent, thought)
}

func moderatorFallbackText(task *Task, thought ThinkOutput) string {
	focus := strings.TrimSpace(thought.TeachingFocus)
	if focus != "" && focus != task.Text {
		return fmt.Sprintf("先把这一点说清楚：%s。", focus)
	}
	if task != nil && task.ID == "ximen-decides" {
		return "这事先关起门查，不许往外传。玳安去把秋菊和昨夜值更的人叫来补话，月娘把各房的人先压住，年节里谁也不许再嚷。"
	}
	topic := strings.TrimSpace(task.ID)
	if strings.TrimSpace(task.Text) != "" {
		return fmt.Sprintf("先回到眼前这件事：%s。", task.Text)
	}
	if topic == "" {
		topic = "这件事"
	}
	return fmt.Sprintf("先回到%s上，别让话头散了。", topic)
}

func defaultSpeechKind(agent *Agent) string {
	if agent.Moderator {
		return "initiate"
	}
	return "speak"
}

func shortReason(reason string) string {
	reason = strings.TrimSpace(reason)
	runes := []rune(reason)
	if len(runes) <= 10 {
		return reason
	}
	return string(runes[:10])
}

func taskIDForIntent(agent *Agent, thought Thought) string {
	if agent.TaskAuthority {
		return thought.TaskID
	}
	return ""
}

func publicTurnTaskID(intent Intent, reaction ReactionWindow) string {
	if intent.TaskID != "" {
		return intent.TaskID
	}
	if reaction.Open {
		return reaction.TaskID
	}
	return ""
}

func publicTurnKey(agentID, taskID string) string {
	return agentID + ":" + taskID
}

func (rt *Runtime) recordPublicTurn(intent Intent) {
	agent := rt.agentByID(intent.AgentID)
	if agent == nil || agent.Moderator || rt.Scene.IsPrivateAction(intent.Kind) {
		return
	}
	taskID := publicTurnTaskID(intent, rt.Reaction)
	if taskID == "" {
		return
	}
	rt.publicTurns[publicTurnKey(intent.AgentID, taskID)]++
}

func (rt *Runtime) publicTurnsFor(agentID, taskID string) int {
	if taskID == "" {
		return 0
	}
	return rt.publicTurns[publicTurnKey(agentID, taskID)]
}

func (rt *Runtime) publicTurnsInTask(taskID string) int {
	if taskID == "" {
		return 0
	}
	total := 0
	for _, agent := range rt.Scene.Agents {
		total += rt.publicTurnsFor(agent.ID, taskID)
	}
	return total
}

func (rt *Runtime) stayTurnsFor(taskID string) int {
	if taskID == "" {
		return 0
	}
	return rt.stayTurns[taskID]
}

func applyPublicTurnDebt(priority float64, turns int) float64 {
	if turns <= 0 {
		return priority
	}
	factor := 1.0 - 0.35*float64(turns)
	if factor < 0.35 {
		factor = 0.35
	}
	return priority * factor
}

func (rt *Runtime) recentPublicAddressed(agent *Agent) bool {
	if agent == nil || len(rt.Log) == 0 {
		return false
	}
	for i := len(rt.Log) - 1; i >= 0 && i >= len(rt.Log)-3; i-- {
		event := rt.Log[i]
		if event.Speaker == "Scene" || event.Speaker == agent.Name {
			continue
		}
		for _, name := range agentAddressNames(agent) {
			if strings.Contains(event.Text, name) {
				return true
			}
		}
	}
	return false
}

func agentAddressNames(agent *Agent) []string {
	names := []string{agent.Name}
	runes := []rune(agent.Name)
	if len(runes) > 1 {
		names = append(names, string(runes[1:]))
	}
	return names
}

func (rt *Runtime) applyRepeatPenalty(intent Intent) float64 {
	text := normalizeForSimilarity(intent.Text)
	if text == "" {
		return intent.Priority
	}
	if rt.recentSpeakerRepeat(intent.AgentID, intent.Text, 8) {
		return intent.Priority * 0.5
	}
	return intent.Priority
}

func (rt *Runtime) recentSpeakerRepeat(agentID, text string, window int) bool {
	normalized := normalizeForSimilarity(text)
	if normalized == "" {
		return false
	}
	start := len(rt.Log) - 8
	if window > 0 {
		start = len(rt.Log) - window
	}
	if start < 0 {
		start = 0
	}
	for _, event := range rt.Log[start:] {
		if event.Speaker != rt.agentName(agentID) {
			continue
		}
		if similarText(normalized, normalizeForSimilarity(event.Text)) {
			return true
		}
	}
	return false
}

func normalizeForSimilarity(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	var b strings.Builder
	for _, r := range text {
		if r == ' ' || r == '\n' || r == '\t' || strings.ContainsRune("，。！？；：,.!?;:、（）()\"'“”‘’", r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (rt *Runtime) cleanSpeakerText(agent *Agent, text string) (string, bool) {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return "", false
	}
	if rt.containsForbiddenAddress(cleaned) {
		return "", false
	}
	for _, other := range rt.Scene.Agents {
		if other.ID == agent.ID {
			continue
		}
		prefixes := []string{other.Name + ":", other.Name + "："}
		for _, prefix := range prefixes {
			if strings.HasPrefix(cleaned, prefix) {
				return "", false
			}
		}
	}
	selfPrefixes := []string{agent.Name + ":", agent.Name + "："}
	for _, prefix := range selfPrefixes {
		if strings.HasPrefix(cleaned, prefix) {
			cleaned = strings.TrimSpace(strings.TrimPrefix(cleaned, prefix))
		}
	}
	return cleaned, true
}

func (rt *Runtime) containsForbiddenAddress(text string) bool {
	if rt.Scene == nil {
		return false
	}
	for _, agent := range rt.Scene.Agents {
		for _, bad := range agent.ForbiddenAddr {
			bad = strings.TrimSpace(bad)
			if bad == "" {
				continue
			}
			if !rt.isValidAddressForAnotherAgent(agent, bad) && strings.Contains(text, bad) {
				return true
			}
			if textAddressesAgentAs(text, agent, bad) {
				return true
			}
		}
	}
	return false
}

func (rt *Runtime) isValidAddressForAnotherAgent(agent *Agent, address string) bool {
	if rt.Scene == nil || agent == nil {
		return false
	}
	for _, other := range rt.Scene.Agents {
		if other.ID == agent.ID {
			continue
		}
		if strings.TrimSpace(other.Name) == address {
			return true
		}
		for _, alias := range other.Aliases {
			if strings.TrimSpace(alias) == address {
				return true
			}
		}
	}
	return false
}

func textAddressesAgentAs(text string, agent *Agent, bad string) bool {
	if agent == nil || bad == "" {
		return false
	}
	targets := append([]string{agent.Name}, agent.Aliases...)
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		patterns := []string{
			target + bad,
			target + "，" + bad,
			target + "。" + bad,
			bad + target,
		}
		for _, pattern := range patterns {
			if strings.Contains(text, pattern) {
				return true
			}
		}
	}
	return false
}

func (rt *Runtime) mentionsNextTask(currentTaskID, text string) bool {
	if strings.TrimSpace(currentTaskID) == "" || strings.TrimSpace(text) == "" || rt.Scene == nil {
		return false
	}
	next := nextTaskAfter(rt.Scene, &Task{ID: currentTaskID})
	if next == nil {
		return false
	}
	return taskMentioned(next, text)
}

func (rt *Runtime) isImplicitTaskCompletion(currentTaskID, text string) bool {
	if strings.TrimSpace(currentTaskID) == "" || strings.TrimSpace(text) == "" {
		return false
	}
	return hasCompletionPhrase(text) || rt.mentionsNextTask(currentTaskID, text)
}

func hasCompletionPhrase(text string) bool {
	compact := normalizeForSimilarity(text)
	if compact == "" {
		return false
	}
	phrases := []string{
		"讲清楚了",
		"这一块讲清楚",
		"这一小节过掉",
		"这小节过掉",
		"先定到这里",
		"先定在这里",
		"转到下一",
		"进入下一",
		"接下来讲",
		"接下来我们进入",
		"点到为止",
		"该让众人表态",
		"该由西门庆定调",
	}
	for _, phrase := range phrases {
		if strings.Contains(compact, normalizeForSimilarity(phrase)) {
			return true
		}
	}
	return false
}

func ximenFinalLineRegresses(text string) bool {
	compact := normalizeForSimilarity(text)
	if compact == "" {
		return false
	}
	phrases := []string{
		"接下来该让各人表个态",
		"接下来让各人表态",
		"各人表个态",
		"你头一个说",
		"你先说",
		"换一桩来论",
		"转入各人表态",
	}
	for _, phrase := range phrases {
		if strings.Contains(compact, normalizeForSimilarity(phrase)) {
			return true
		}
	}
	return false
}

func cleanXimenSelfReference(text string) string {
	replacements := map[string]string{
		"老爷方才也说了，":   "",
		"老爷方才已经点过你，": "我方才已经点过你，",
		"老爷亲自开口":     "我亲自开口",
		"替老爷拿个主意":    "我拿个主意",
		"老爷也在":       "我也在",
	}
	for old, repl := range replacements {
		text = strings.ReplaceAll(text, old, repl)
	}
	return strings.TrimSpace(text)
}

func taskMentioned(task *Task, text string) bool {
	if task == nil {
		return false
	}
	haystack := strings.ToLower(text)
	id := strings.ToLower(strings.TrimSpace(task.ID))
	if id != "" && strings.Contains(haystack, id) {
		return true
	}
	compactHaystack := strings.ToLower(normalizeForSimilarity(text))
	if compactHaystack == "" {
		return false
	}
	for _, token := range taskMentionTokens(task) {
		if strings.Contains(compactHaystack, token) {
			return true
		}
	}
	return false
}

func taskMentionTokens(task *Task) []string {
	if task == nil {
		return nil
	}
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() >= 4 {
			tokens = append(tokens, strings.ToLower(b.String()))
		}
		b.Reset()
	}
	for _, r := range task.Text {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func similarText(a, b string) bool {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) < 12 || len(br) < 12 {
		return false
	}
	shorter := len(ar)
	if len(br) < shorter {
		shorter = len(br)
	}
	prefix := shorter
	if prefix > 24 {
		prefix = 24
	}
	return string(ar[:prefix]) == string(br[:prefix])
}

func (rt *Runtime) agentName(agentID string) string {
	if agent := rt.agentByID(agentID); agent != nil {
		return agent.Name
	}
	return agentID
}

func taskID(task *Task) string {
	if task == nil {
		return ""
	}
	return task.ID
}

func (rt *Runtime) taskPubliclyIntroduced(task *Task) bool {
	if task == nil {
		return true
	}
	return task.Complete || rt.LastTaskID == task.ID
}

func normalizeReactionOutput(out SpeakOutput) ReactionOutput {
	reaction := out.Reaction
	if reaction.Action == "" {
		reaction = out.ReactionAlias
	}
	reaction.Action = strings.ToLower(strings.TrimSpace(reaction.Action))
	switch reaction.Action {
	case "open", "close":
	default:
		reaction.Action = "none"
	}
	if reaction.MaxTurns < 0 {
		reaction.MaxTurns = 0
	}
	if reaction.Action == "open" && reaction.MaxTurns == 0 {
		reaction.Action = "none"
	}
	return reaction
}

func hasExplicitReactionAction(out SpeakOutput) bool {
	return strings.TrimSpace(out.Reaction.Action) != "" || strings.TrimSpace(out.ReactionAlias.Action) != ""
}

func normalizeTaskStatus(out SpeakOutput) string {
	if out.CompleteTask {
		return "complete"
	}
	switch strings.ToLower(strings.TrimSpace(out.TaskStatus)) {
	case "complete", "completed", "done":
		return "complete"
	default:
		return "continue"
	}
}

func (rt *Runtime) applyReactionAfterSpeech(intent Intent) {
	if rt.Scene.IsPrivateAction(intent.Kind) {
		return
	}
	if intent.Reaction.Action == "open" {
		rt.openReactionWindow(intent.AgentID, intent.TaskID, intent.Reaction.MaxTurns, "agent_request")
		rt.applyYieldFloor(intent)
		return
	}
	if rt.Reaction.Open && intent.TaskID == "" {
		rt.useReactionTurn(intent.AgentID)
	}
	if intent.Reaction.Action == "close" {
		rt.closeReactionWindow("agent_request")
		return
	}
	if rt.Reaction.Open && rt.Reaction.UsedTurns >= rt.Reaction.MaxTurns {
		rt.closeReactionWindow("turn_budget_exhausted")
	}
}

func (rt *Runtime) applyYieldFloor(intent Intent) {
	agent := rt.agentByID(intent.AgentID)
	if agent == nil || !agent.Moderator {
		return
	}
	yieldMS := intent.YieldFloorMS
	if yieldMS < 1 {
		yieldMS = 4000
	}
	state := rt.ensureAgentState(intent.AgentID)
	state.SpeakBlockedUntil = time.Now().Add(time.Duration(yieldMS) * time.Millisecond)
	rt.trace("agent %s yielded floor for %dms", agent.Name, yieldMS)
	rt.logEvent("agent.floor_yielded", map[string]any{
		"tick":        rt.Tick,
		"agent_id":    intent.AgentID,
		"agent":       agent.Name,
		"task_id":     intent.TaskID,
		"duration_ms": yieldMS,
	})
}

func (rt *Runtime) agentSpeakBlocked(agent *Agent, state *AgentState, now time.Time) bool {
	if !agent.Moderator || state.SpeakBlockedUntil.IsZero() || !now.Before(state.SpeakBlockedUntil) {
		return false
	}
	rt.logEvent("agent.speak_gate_skipped", map[string]any{
		"tick":     rt.Tick,
		"agent_id": agent.ID,
		"agent":    agent.Name,
		"reason":   "floor_yielded",
	})
	return true
}

func (rt *Runtime) useReactionTurn(agentID string) {
	rt.Reaction.UsedTurns++
	rt.trace("reaction window turn used=%d max=%d", rt.Reaction.UsedTurns, rt.Reaction.MaxTurns)
	rt.timelineLine("reaction used: %d/%d", rt.Reaction.UsedTurns, rt.Reaction.MaxTurns)
	rt.logEvent("reaction_window.turn_used", map[string]any{
		"tick":       rt.Tick,
		"used_turns": rt.Reaction.UsedTurns,
		"max_turns":  rt.Reaction.MaxTurns,
		"task_id":    rt.Reaction.TaskID,
		"agent_id":   agentID,
	})
}

func (rt *Runtime) openReactionWindow(args ...any) {
	if !rt.Scene.Reaction.Enabled {
		return
	}
	ownerAgentID := ""
	taskID := ""
	maxTurns := 0
	reason := ""
	if len(args) == 3 {
		taskID, _ = args[0].(string)
		maxTurns, _ = args[1].(int)
		reason, _ = args[2].(string)
	} else if len(args) >= 4 {
		ownerAgentID, _ = args[0].(string)
		taskID, _ = args[1].(string)
		maxTurns, _ = args[2].(int)
		reason, _ = args[3].(string)
	}
	if maxTurns < 1 {
		maxTurns = rt.Scene.Reaction.DefaultMaxTurns
	}
	if maxTurns < 1 {
		maxTurns = 1
	}
	rt.NextReactionEpoch++
	rt.Reaction = ReactionWindow{
		Open:         true,
		TaskID:       taskID,
		OwnerAgentID: ownerAgentID,
		Epoch:        rt.NextReactionEpoch,
		MaxTurns:     maxTurns,
		UsedTurns:    0,
		MaxSilence:   max(2, maxTurns),
	}
	rt.trace("reaction window opened task=%s maxTurns=%d reason=%s", taskID, maxTurns, reason)
	rt.timelineLine("reaction open: task=%s max=%d", taskID, maxTurns)
	rt.logEvent("reaction_window.opened", map[string]any{
		"tick":         rt.Tick,
		"task_id":      taskID,
		"owner":        ownerAgentID,
		"epoch":        rt.Reaction.Epoch,
		"target_roles": rt.Scene.Reaction.TargetRoles,
		"max_turns":    maxTurns,
		"max_silence":  rt.Reaction.MaxSilence,
		"reason":       reason,
	})
}

func (rt *Runtime) observeReactionSilence(agent *Agent, reason string) {
	if !rt.Reaction.Open || !rt.reactionTargets(agent) {
		return
	}
	rt.Reaction.SilenceCount++
	rt.logEvent("reaction_window.silence", map[string]any{
		"tick":          rt.Tick,
		"agent_id":      agent.ID,
		"agent":         agent.Name,
		"task_id":       rt.Reaction.TaskID,
		"silence_count": rt.Reaction.SilenceCount,
		"max_silence":   rt.Reaction.MaxSilence,
		"reason":        reason,
	})
	if rt.Reaction.MaxSilence > 0 && rt.Reaction.SilenceCount >= rt.Reaction.MaxSilence {
		rt.closeReactionWindow("silence_budget_exhausted")
	}
}

func (rt *Runtime) closeReactionWindow(reason string) {
	if !rt.Reaction.Open {
		return
	}
	rt.trace("reaction window closed task=%s used=%d max=%d reason=%s", rt.Reaction.TaskID, rt.Reaction.UsedTurns, rt.Reaction.MaxTurns, reason)
	rt.timelineLine("reaction closed: task=%s used=%d/%d", rt.Reaction.TaskID, rt.Reaction.UsedTurns, rt.Reaction.MaxTurns)
	rt.logEvent("reaction_window.closed", map[string]any{
		"tick":       rt.Tick,
		"task_id":    rt.Reaction.TaskID,
		"epoch":      rt.Reaction.Epoch,
		"used_turns": rt.Reaction.UsedTurns,
		"max_turns":  rt.Reaction.MaxTurns,
		"reason":     reason,
	})
	rt.Reaction = ReactionWindow{}
}

func (rt *Runtime) focusTask() *Task {
	if rt.Reaction.Open && rt.Reaction.TaskID != "" {
		for i := range rt.Scene.Tasks {
			if rt.Scene.Tasks[i].ID == rt.Reaction.TaskID {
				return &rt.Scene.Tasks[i]
			}
		}
	}
	if rt.Reaction.Open && rt.LastTaskID != "" {
		for i := range rt.Scene.Tasks {
			if rt.Scene.Tasks[i].ID == rt.LastTaskID {
				return &rt.Scene.Tasks[i]
			}
		}
	}
	if rt.Scene.TaskPolicy == TaskPolicyLoose {
		return rt.softTaskContext()
	}
	return rt.nextTask()
}

func (rt *Runtime) softTaskContext() *Task {
	if rt.LastTaskID != "" {
		for i := range rt.Scene.Tasks {
			if rt.Scene.Tasks[i].ID == rt.LastTaskID && !rt.Scene.Tasks[i].Complete && !rt.Scene.Tasks[i].Shifted {
				return &rt.Scene.Tasks[i]
			}
		}
	}
	for i := range rt.Scene.Tasks {
		if !rt.Scene.Tasks[i].Complete && !rt.Scene.Tasks[i].Shifted {
			return &rt.Scene.Tasks[i]
		}
	}
	if len(rt.Scene.Tasks) == 0 {
		return nil
	}
	return &rt.Scene.Tasks[len(rt.Scene.Tasks)-1]
}

func (rt *Runtime) nextTask() *Task {
	for i := range rt.Scene.Tasks {
		if !rt.Scene.Tasks[i].Complete {
			return &rt.Scene.Tasks[i]
		}
	}
	return nil
}

func (rt *Runtime) completeTask(id string) {
	for i := range rt.Scene.Tasks {
		if rt.Scene.Tasks[i].ID == id {
			rt.Scene.Tasks[i].Complete = true
			return
		}
	}
}

func (rt *Runtime) shiftTask(id string) {
	for i := range rt.Scene.Tasks {
		if rt.Scene.Tasks[i].ID == id {
			rt.Scene.Tasks[i].Shifted = true
			return
		}
	}
}

func (rt *Runtime) shouldFinishAfterTasks() bool {
	if rt.Scene.TaskPolicy == TaskPolicyLoose {
		return false
	}
	if len(rt.Scene.Tasks) == 0 {
		return false
	}
	if rt.Reaction.Open {
		return false
	}
	for _, task := range rt.Scene.Tasks {
		if !task.Complete {
			return false
		}
	}
	return true
}

func memoryKey(agentID, taskID string, mem Memory) string {
	return agentID + ":" + taskID + ":" + mem.Text
}

func (rt *Runtime) retrieveMemories(agent *Agent, task *Task, limit int) []Memory {
	needle := rt.Scene.Topic + " " + rt.Scene.Setting
	if task != nil {
		needle += " " + task.ID + " " + task.Text
	}
	for _, evt := range tailEvents(rt.Log, 4) {
		needle += " " + evt.Text
	}
	needle = strings.ToLower(needle)

	type scored struct {
		mem  Memory
		sal  float64
		hits int
	}
	var matches []scored
	for i := range agent.Memories {
		mem := &agent.Memories[i]
		hits := 0
		for _, topic := range mem.Topics {
			if strings.Contains(needle, strings.ToLower(topic)) {
				hits++
			}
		}
		for _, tw := range mem.TriggerWords {
			if strings.Contains(needle, strings.ToLower(tw)) {
				hits++
			}
		}
		if hits > 0 {
			matches = append(matches, scored{mem: *mem, sal: mem.Salience, hits: hits})
		}
	}

	var high, low []scored
	for _, m := range matches {
		if m.hits >= 2 {
			high = append(high, m)
		} else {
			low = append(low, m)
		}
	}
	sort.SliceStable(high, func(i, j int) bool { return high[i].sal > high[j].sal })

	ratio := rt.Scene.Memory.RandomSampleRatio
	decay := rt.Scene.Memory.DecayOnRepeat
	highLimit := limit - int(float64(limit)*ratio)
	if highLimit > len(high) {
		highLimit = len(high)
	}
	lowLimit := limit - highLimit

	rt.mu.Lock()
	seen := map[string]bool{}
	for text, ok := range rt.recentMemTexts[agent.ID] {
		seen[text] = ok
	}
	rt.mu.Unlock()
	skipDecay := func(text string) bool {
		return seen != nil && seen[text] && rand.Float64() < decay
	}

	out := make([]Memory, 0, limit)
	highTaken := 0
	for i := 0; i < len(high) && highTaken < highLimit; i++ {
		if skipDecay(high[i].mem.Text) {
			continue
		}
		out = append(out, high[i].mem)
		highTaken++
	}

	if lowLimit < limit-len(out) {
		lowLimit = limit - len(out)
	}
	rand.Shuffle(len(low), func(i, j int) { low[i], low[j] = low[j], low[i] })
	lowTaken := 0
	for i := 0; i < len(low) && lowTaken < lowLimit; i++ {
		if skipDecay(low[i].mem.Text) {
			continue
		}
		out = append(out, low[i].mem)
		lowTaken++
	}

	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })

	nextSeen := map[string]bool{}
	for _, m := range out {
		nextSeen[m.Text] = true
	}
	rt.mu.Lock()
	rt.recentMemTexts[agent.ID] = nextSeen
	rt.mu.Unlock()
	return out
}

func (rt *Runtime) agentByID(id string) *Agent {
	for _, agent := range rt.Scene.Agents {
		if agent.ID == id {
			return agent
		}
	}
	return nil
}

func (rt *Runtime) RunPump(duration, interval time.Duration) {
	if interval <= 0 {
		interval = 120 * time.Millisecond
	}
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) && !rt.Done {
		rt.Pump(time.Now())
		time.Sleep(interval)
	}
	graceDeadline := time.Now().Add(45 * time.Second)
	for rt.InFlightThinks > 0 && time.Now().Before(graceDeadline) && !rt.Done {
		rt.Pump(time.Now())
		time.Sleep(interval)
	}
	rt.Pump(time.Now())
}

func (rt *Runtime) appendPublicEvent(speaker, kind, text string) Event {
	rt.NextEventID++
	event := Event{ID: rt.NextEventID, Tick: rt.Tick, Speaker: speaker, Kind: kind, Text: text}
	rt.Log = append(rt.Log, event)
	rt.timelineLine("%s: %s", speaker, text)
	rt.observePublicEvent(event)
	return event
}

func (rt *Runtime) appendPrivateEvent(agentID, agent, actionType, taskID, reason, text string) PrivateEvent {
	evt := PrivateEvent{Tick: rt.Tick, AgentID: agentID, Agent: agent, TaskID: taskID, ActionType: actionType, Reason: reason, Text: text}
	rt.PrivateEvents = append(rt.PrivateEvents, evt)
	rt.timelineLine("%s %s: %s", agent, actionType, text)
	rt.logEvent("agent.private_action", map[string]any{
		"tick":        rt.Tick,
		"agent_id":    agentID,
		"agent":       agent,
		"task_id":     taskID,
		"action_type": actionType,
		"reason":      reason,
		"chars":       len([]rune(text)),
	})
	return evt
}

func (rt *Runtime) observePublicEvent(event Event) {
	for _, state := range rt.AgentStates {
		state.LastObservedEventID = event.ID
	}
	rt.logEvent("agent.observe_events", map[string]any{
		"tick":     rt.Tick,
		"event_id": event.ID,
		"speaker":  event.Speaker,
		"kind":     event.Kind,
		"agents":   len(rt.AgentStates),
	})
}

func (rt *Runtime) latestEventID() int {
	if len(rt.Log) == 0 {
		return 0
	}
	return rt.Log[len(rt.Log)-1].ID
}

func (rt *Runtime) setAgentMode(agentID string, mode AgentMode, fields map[string]any) {
	state := rt.ensureAgentState(agentID)
	previous := state.Mode
	state.Mode = mode
	now := time.Now()
	switch mode {
	case AgentThinking:
		state.LastThinkAt = now
		if fields != nil {
			if snapshot, ok := fields["snapshot_event_id"].(int); ok {
				state.ThinkSnapshotEventID = snapshot
			}
		}
	case AgentError:
		if fields != nil {
			if errText, ok := fields["error"].(string); ok {
				state.LastError = errText
			}
		}
	}
	logFields := map[string]any{
		"tick":          rt.Tick,
		"agent_id":      agentID,
		"previous_mode": previous,
		"mode":          mode,
	}
	if fields != nil {
		for key, value := range fields {
			logFields[key] = value
		}
	}
	rt.logEvent("agent.state_changed", logFields)
}

func (rt *Runtime) ensureAgentState(agentID string) *AgentState {
	state, ok := rt.AgentStates[agentID]
	if ok {
		return state
	}
	state = &AgentState{AgentID: agentID, Mode: AgentListening}
	rt.AgentStates[agentID] = state
	return state
}

func (rt *Runtime) recordPendingThought(agentID string, thought Thought) {
	state := rt.ensureAgentState(agentID)
	state.PendingThought = &thought
	state.ThinkSnapshotEventID = thought.ThinkSnapshotEventID
	state.LastObservedEventID = rt.latestEventID()
	if thought.Error != "" {
		state.LastError = thought.Error
		state.Mode = AgentError
		return
	}
	if state.Mode == AgentThinking {
		state.Mode = AgentListening
	}
}

func (rt *Runtime) recordPendingIntent(agentID string, intent Intent) {
	state := rt.ensureAgentState(agentID)
	state.PendingSpeakIntent = &intent
}

func (rt *Runtime) markAgentSpoke(intent Intent, clearOthers bool) {
	state := rt.ensureAgentState(intent.AgentID)
	now := time.Now()
	cooldown := time.Duration(rt.Scene.Scheduler.SpeakerCooldownMS) * time.Millisecond
	state.LastSpeakAt = now
	state.CooldownUntil = now.Add(cooldown)
	state.PendingSpeakIntent = nil
	state.Mode = AgentCooldown
	rt.logEvent("agent.cooldown_start", map[string]any{
		"tick":                   rt.Tick,
		"agent_id":               intent.AgentID,
		"cooldown_ms":            rt.Scene.Scheduler.SpeakerCooldownMS,
		"last_observed_event_id": state.LastObservedEventID,
	})
	if clearOthers {
		for id, other := range rt.AgentStates {
			if id == intent.AgentID {
				continue
			}
			if other.Mode == AgentAwaitingArbiter {
				other.Mode = AgentListening
				other.PendingSpeakIntent = nil
			}
		}
	}
}

func nextThinkDue(now time.Time, cfg SchedulerConfig, jitterOffsetMS int) time.Time {
	interval := cfg.ThinkIntervalMS
	if interval < 1 {
		interval = 8000
	}
	if jitterOffsetMS < 0 {
		jitterOffsetMS = 0
	}
	return now.Add(time.Duration(interval+jitterOffsetMS) * time.Millisecond)
}

func stableAgentOffset(agentID string, maxJitterMS int) int {
	if maxJitterMS <= 0 {
		return 0
	}
	sum := 0
	for _, r := range agentID {
		sum += int(r)
	}
	return sum % (maxJitterMS + 1)
}

func (rt *Runtime) trace(format string, args ...any) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.Trace = append(rt.Trace, fmt.Sprintf("%02d "+format, append([]any{rt.Tick}, args...)...))
	if len(rt.Trace) > 200 {
		rt.Trace = rt.Trace[len(rt.Trace)-200:]
	}
}

func (rt *Runtime) logThoughtDone(agent *Agent, thought Thought, start time.Time, usedFallback bool) {
	fields := map[string]any{
		"tick":          rt.Tick,
		"agent_id":      agent.ID,
		"agent":         agent.Name,
		"role":          agent.Role,
		"task_id":       thought.TaskID,
		"should_react":  thought.Output.ShouldReact,
		"urgency":       thought.Output.Urgency,
		"used_fallback": usedFallback,
		"duration_ms":   time.Since(start).Milliseconds(),
	}
	if thought.Error != "" {
		fields["error"] = thought.Error
		rt.timelineLine("%s think error: %s", agent.Name, shortError(thought.Error))
	}
	rt.logEvent("agent.think_done", fields)
	if thought.Error == "" {
		rt.timelineBlock(fmt.Sprintf("%s think llm output", agent.Name), thought.Raw)
	}
}

func (rt *Runtime) logEvent(event string, fields map[string]any) {
	if rt.Logger == nil {
		return
	}
	rt.Logger.Event(event, fields)
}

func (rt *Runtime) saveRawResponse(agent *Agent, phase, taskID, model, raw string) {
	if rt.RawResponses == nil {
		return
	}
	rt.RawResponses.Save(agent, phase, taskID, model, raw)
}

func (rt *Runtime) timelineLine(format string, args ...any) {
	if rt.Timeline == nil {
		return
	}
	rt.Timeline.Line(format, args...)
}

func (rt *Runtime) timelineBlock(header string, body string) {
	if rt.Timeline == nil {
		return
	}
	rt.Timeline.Block(header, body)
}

func (rt *Runtime) setStream(key, value string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.Streaming[key] = value
}

func (rt *Runtime) appendStream(key, delta string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.Streaming[key] += delta
}

func (rt *Runtime) clearStream(key string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.Streaming, key)
}

func (rt *Runtime) streamingSnapshot() map[string]string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make(map[string]string, len(rt.Streaming))
	for key, value := range rt.Streaming {
		out[key] = value
	}
	return out
}

func (rt *Runtime) SaveLog(path string) error {
	return os.WriteFile(path, []byte(renderTimelineSnapshot(rt)), 0644)
}

func renderTimelineSnapshot(rt *Runtime) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# timeline\n\nscene: %s / %s\n\n", rt.Scene.Title, rt.Scene.Topic)
	for _, event := range rt.Log {
		fmt.Fprintf(&b, "%02d  %s: %s\n", event.Tick, event.Speaker, event.Text)
	}
	b.WriteString("\n## latest thoughts\n")
	for _, agent := range rt.Scene.Agents {
		thought, ok := rt.Thoughts[agent.ID]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\n### %s think\n%s\n", agent.Name, firstNonEmpty(thought.Raw, formatThinkOutput(thought.Output)))
	}
	return b.String()
}

func formatThinkOutput(out ThinkOutput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "summary: %s\n", out.Summary)
	fmt.Fprintf(&b, "memory_text: %s\n", out.MemoryText)
	fmt.Fprintf(&b, "urgency: %.2f\n", out.Urgency)
	fmt.Fprintf(&b, "should_react: %v\n", out.ShouldReact)
	fmt.Fprintf(&b, "reaction_kind: %s\n", out.ReactionKind)
	fmt.Fprintf(&b, "teaching_focus: %s", out.TeachingFocus)
	return b.String()
}

func agentNames(agents []*Agent) string {
	if len(agents) == 0 {
		return "none"
	}
	names := make([]string, 0, len(agents))
	for _, agent := range agents {
		names = append(names, agent.Name)
	}
	return strings.Join(names, ",")
}

func truncate(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= maxLen {
		return s
	}
	r := []rune(s)
	return string(r[:maxLen]) + "..."
}

func shortError(err string) string {
	err = strings.Join(strings.Fields(err), " ")
	return truncate(err, 80)
}

func translateMode(mode AgentMode) string {
	switch mode {
	case AgentListening:
		return "听"
	case AgentThinking:
		return "想"
	case AgentSpeakGate:
		return "说"
	case AgentAwaitingArbiter:
		return "等"
	case AgentCooldown:
		return "冷"
	case AgentError:
		return "错"
	default:
		return string(mode)
	}
}
