package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type XMLScene struct {
	XMLName       xml.Name         `xml:"scene"`
	ID            string           `xml:"id,attr"`
	Title         string           `xml:"title,attr"`
	TaskPolicy    string           `xml:"task-policy,attr"`
	Setting       string           `xml:"setting"`
	Topic         string           `xml:"topic"`
	Reaction      XMLReaction      `xml:"reaction-window"`
	Scheduler     XMLScheduler     `xml:"scheduler"`
	InitialState  XMLInitialState  `xml:"initial-state"`
	Tasks         []XMLTask        `xml:"tasks>task"`
	Agents        []XMLAgent       `xml:"agents>agent"`
	LooseMemories []XMLLooseMemory `xml:"loose-memories>memory"`
	Prompts       XMLScenePrompts  `xml:"scene-prompts"`
	MemoryConfig  XMLMemoryConfig  `xml:"memory-config"`
}

type XMLMemoryConfig struct {
	RandomSampleRatio string `xml:"random-sample-ratio"`
	DecayOnRepeat     string `xml:"decay-on-repeat"`
}

type XMLScenePrompts struct {
	TaskWord              string             `xml:"task-word"`
	PublicLabel           string             `xml:"public-label"`
	PrivateLabel          string             `xml:"private-label"`
	ThinkStyle            string             `xml:"think-style"`
	StopRule              string             `xml:"stop-rule"`
	ModeratorSpeakRules   string             `xml:"moderator-speak-rules"`
	ParticipantSpeakRules string             `xml:"participant-speak-rules"`
	PrivateActions        []XMLPrivateAction `xml:"private-actions>action"`
}

type XMLPrivateAction struct {
	ID    string `xml:"id,attr"`
	Label string `xml:"label,attr"`
}

type XMLReaction struct {
	Enabled         string `xml:"enabled,attr"`
	DefaultMaxTurns string `xml:"default-max-turns,attr"`
	TargetRoles     string `xml:"target-roles,attr"`
}

type XMLScheduler struct {
	ThinkIntervalMS     string `xml:"think-interval-ms,attr"`
	ThinkJitterMS       string `xml:"think-jitter-ms,attr"`
	MaxConcurrentThinks string `xml:"max-concurrent-thinks,attr"`
	SpeakerCooldownMS   string `xml:"speaker-cooldown-ms,attr"`
	StartAgents         string `xml:"start-agents,attr"`
}

type XMLInitialState struct {
	Start []XMLStartAgent `xml:"start"`
}

type XMLStartAgent struct {
	Agent string `xml:"agent,attr"`
}

type XMLTask struct {
	ID   string `xml:"id,attr"`
	Text string `xml:",chardata"`
}

type XMLAgent struct {
	ID            string      `xml:"id,attr"`
	Name          string      `xml:"name,attr"`
	Role          string      `xml:"role,attr"`
	Moderator     string      `xml:"moderator,attr"`
	TaskAuthority string      `xml:"task-authority,attr"`
	FloorPriority string      `xml:"floor-priority,attr"`
	Aliases       string      `xml:"aliases,attr"`
	ForbiddenAddr string      `xml:"forbidden-addresses,attr"`
	Public        string      `xml:"public"`
	Private       string      `xml:"private"`
	Memories      []XMLMemory `xml:"memory"`
}

type XMLMemory struct {
	Topics       string `xml:"topics,attr"`
	Emotion      string `xml:"emotion,attr"`
	Salience     string `xml:"salience,attr"`
	TriggerWords string `xml:"trigger-words,attr"`
	Text         string `xml:",chardata"`
}

type XMLLooseMemory struct {
	Agent        string `xml:"agent,attr"`
	Topics       string `xml:"topics,attr"`
	Emotion      string `xml:"emotion,attr"`
	Salience     string `xml:"salience,attr"`
	TriggerWords string `xml:"trigger-words,attr"`
	Text         string `xml:",chardata"`
}

type Scene struct {
	ID         string
	Title      string
	TaskPolicy string
	Setting    string
	Topic      string
	Reaction   ReactionConfig
	Scheduler  SchedulerConfig
	Prompts    ScenePrompts
	Tasks      []Task
	Agents     []*Agent
	Memory     MemoryConfig
}

type MemoryConfig struct {
	RandomSampleRatio float64
	DecayOnRepeat     float64
}

type ScenePrompts struct {
	TaskWord              string
	PublicLabel           string
	PrivateLabel          string
	ThinkStyle            string
	StopRule              string
	ModeratorSpeakRules   string
	ParticipantSpeakRules string
	PrivateActions        []PrivateAction
}

type PrivateAction struct {
	ID    string
	Label string
}

func (s *Scene) IsPrivateAction(kind string) bool {
	for _, a := range s.Prompts.PrivateActions {
		if a.ID == kind {
			return true
		}
	}
	return false
}

type ReactionConfig struct {
	Enabled         bool
	DefaultMaxTurns int
	TargetRoles     []string
}

type SchedulerConfig struct {
	ThinkIntervalMS     int
	ThinkJitterMS       int
	MaxConcurrentThinks int
	SpeakerCooldownMS   int
	StartAgents         []string
}

type Task struct {
	ID       string
	Text     string
	Complete bool
	Shifted  bool
}

const (
	TaskPolicyStrict = "strict"
	TaskPolicyLoose  = "loose"
)

type Agent struct {
	ID            string
	Name          string
	Role          string
	Moderator     bool
	TaskAuthority bool
	FloorPriority float64
	Aliases       []string
	ForbiddenAddr []string
	Public        string
	Private       string
	Memories      []Memory
}

type Memory struct {
	Topics       []string
	Emotion      string
	Salience     float64
	Text         string
	Source       string
	TriggerWords []string
}

func LoadScene(path string) (*Scene, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var xs XMLScene
	if err := xml.Unmarshal(raw, &xs); err != nil {
		return nil, err
	}

	scene := &Scene{
		ID:         xs.ID,
		Title:      xs.Title,
		TaskPolicy: normalizeTaskPolicy(xs.TaskPolicy),
		Setting:    clean(xs.Setting),
		Topic:      clean(xs.Topic),
		Reaction:   reactionConfigFromXML(xs.Reaction),
		Scheduler:  schedulerConfigFromXML(xs.Scheduler, xs.InitialState),
		Prompts:    scenePromptsFromXML(xs.Prompts),
		Memory:     memoryConfigFromXML(xs.MemoryConfig),
	}

	for _, xt := range xs.Tasks {
		scene.Tasks = append(scene.Tasks, Task{ID: xt.ID, Text: clean(xt.Text)})
	}

	byID := map[string]*Agent{}
	for _, xa := range xs.Agents {
		agent := &Agent{
			ID:            xa.ID,
			Name:          xa.Name,
			Role:          xa.Role,
			Moderator:     parseBool(xa.Moderator),
			TaskAuthority: parseBool(xa.TaskAuthority),
			FloorPriority: parseFloat(xa.FloorPriority, 0),
			Aliases:       splitTopics(xa.Aliases),
			ForbiddenAddr: splitTopics(xa.ForbiddenAddr),
			Public:        clean(xa.Public),
			Private:       clean(xa.Private),
		}
		for _, xm := range xa.Memories {
			agent.Memories = append(agent.Memories, memoryFromXML(xm.Topics, xm.Emotion, xm.Salience, xm.TriggerWords, xm.Text, "agent"))
		}
		scene.Agents = append(scene.Agents, agent)
		byID[agent.ID] = agent
	}

	for _, loose := range xs.LooseMemories {
		agent, ok := byID[loose.Agent]
		if !ok {
			return nil, fmt.Errorf("loose memory references unknown agent %q", loose.Agent)
		}
		agent.Memories = append(agent.Memories, memoryFromXML(loose.Topics, loose.Emotion, loose.Salience, loose.TriggerWords, loose.Text, "scene-normalized"))
	}

	return scene, nil
}

func normalizeTaskPolicy(in string) string {
	switch strings.ToLower(strings.TrimSpace(in)) {
	case "", TaskPolicyStrict:
		return TaskPolicyStrict
	case TaskPolicyLoose:
		return TaskPolicyLoose
	default:
		return TaskPolicyStrict
	}
}

func reactionConfigFromXML(xr XMLReaction) ReactionConfig {
	maxTurns, err := strconv.Atoi(strings.TrimSpace(xr.DefaultMaxTurns))
	if err != nil || maxTurns < 1 {
		maxTurns = 1
	}
	return ReactionConfig{
		Enabled:         parseBool(xr.Enabled),
		DefaultMaxTurns: maxTurns,
		TargetRoles:     splitTopics(xr.TargetRoles),
	}
}

func memoryConfigFromXML(xm XMLMemoryConfig) MemoryConfig {
	return MemoryConfig{
		RandomSampleRatio: parseFloat(xm.RandomSampleRatio, 0.5),
		DecayOnRepeat:     parseFloat(xm.DecayOnRepeat, 0.5),
	}
}

func schedulerConfigFromXML(xs XMLScheduler, initial XMLInitialState) SchedulerConfig {
	return SchedulerConfig{
		ThinkIntervalMS:     parsePositiveInt(xs.ThinkIntervalMS, 8000),
		ThinkJitterMS:       parseNonNegativeInt(xs.ThinkJitterMS, 1500),
		MaxConcurrentThinks: parsePositiveInt(xs.MaxConcurrentThinks, 2),
		SpeakerCooldownMS:   parseNonNegativeInt(xs.SpeakerCooldownMS, 2500),
		StartAgents:         startAgentsFromXML(xs.StartAgents, initial),
	}
}

func scenePromptsFromXML(xp XMLScenePrompts) ScenePrompts {
	prompts := ScenePrompts{
		TaskWord:              firstNonEmptyStr(clean(xp.TaskWord), "小节"),
		PublicLabel:           firstNonEmptyStr(clean(xp.PublicLabel), "大厅"),
		PrivateLabel:          firstNonEmptyStr(clean(xp.PrivateLabel), "私人看板"),
		ThinkStyle:            clean(xp.ThinkStyle),
		StopRule:              clean(xp.StopRule),
		ModeratorSpeakRules:   clean(xp.ModeratorSpeakRules),
		ParticipantSpeakRules: clean(xp.ParticipantSpeakRules),
	}
	for _, xa := range xp.PrivateActions {
		if id := strings.TrimSpace(xa.ID); id != "" {
			prompts.PrivateActions = append(prompts.PrivateActions, PrivateAction{
				ID:    id,
				Label: firstNonEmptyStr(strings.TrimSpace(xa.Label), id),
			})
		}
	}
	if len(prompts.PrivateActions) == 0 {
		prompts.PrivateActions = []PrivateAction{{ID: "note", Label: "笔记"}}
	}
	return prompts
}

func firstNonEmptyStr(a, b string) string {
	a = strings.TrimSpace(a)
	if a != "" {
		return a
	}
	return b
}

func parseFloat(in string, fallback float64) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(in), 64)
	if err != nil {
		return fallback
	}
	return value
}

func startAgentsFromXML(attr string, initial XMLInitialState) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range splitTopics(attr) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, start := range initial.Start {
		id := strings.TrimSpace(start.Agent)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func parsePositiveInt(in string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(in))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func parseNonNegativeInt(in string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(in))
	if err != nil || value < 0 {
		return fallback
	}
	return value
}

func parseBool(in string) bool {
	switch strings.ToLower(strings.TrimSpace(in)) {
	case "1", "true", "yes", "on", "enabled":
		return true
	default:
		return false
	}
}

func memoryFromXML(topics, emotion, salience, triggerWords, text, source string) Memory {
	score, err := strconv.ParseFloat(strings.TrimSpace(salience), 64)
	if err != nil {
		score = 0.5
	}
	return Memory{
		Topics:       splitTopics(topics),
		Emotion:      strings.TrimSpace(emotion),
		Salience:     score,
		TriggerWords: splitTopics(triggerWords),
		Text:         clean(text),
		Source:       source,
	}
}

func splitTopics(in string) []string {
	parts := strings.Split(in, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func clean(in string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(in)), " ")
}
