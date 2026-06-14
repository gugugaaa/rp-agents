package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type ThinkOutput struct {
	Summary       string  `json:"summary"`
	MemoryText    string  `json:"memory_text"`
	Urgency       float64 `json:"urgency"`
	ShouldReact   bool    `json:"should_react"`
	ReactionKind  string  `json:"reaction_kind"`
	TeachingFocus string  `json:"teaching_focus"`
}

type SpeakOutput struct {
	Action           string         `json:"action"`
	ShouldSpeak      bool           `json:"should_speak"`
	Priority         float64        `json:"priority"`
	Kind             string         `json:"kind"`
	Text             string         `json:"text"`
	Reason           string         `json:"reason"`
	TaskStatus       string         `json:"task_status"`
	CompleteTask     bool           `json:"complete_task"`
	Reaction         ReactionOutput `json:"reaction_window"`
	ReactionAlias    ReactionOutput `json:"reaction"`
	DelayNextThinkMS int            `json:"delay_next_think_ms"`
	YieldFloorMS     int            `json:"yield_floor_ms"`
	StayOnTask       bool           `json:"stay_on_task"`
	ShiftFocus       bool           `json:"shift_focus"`
}

type ReactionOutput struct {
	Action   string `json:"action"`
	MaxTurns int    `json:"max_turns"`
}

func buildThinkPrompt(scene *Scene, agent *Agent, task *Task, log []Event, memories []Memory, window ReactionWindow, thinkHistory []string, taskPubliclyIntroduced bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "场景：%s\n主题：%s\n设定：%s\n\n", scene.Title, scene.Topic, scene.Setting)
	fmt.Fprintf(&b, "角色：%s / %s\n公开设定：%s\n私有倾向：%s\n", agent.Name, agent.Role, agent.Public, agent.Private)
	taskWord := defaultTaskWord(scene)
	if task != nil {
		fmt.Fprintf(&b, "\n%s：%s - %s\n", taskContextLabel(scene), task.ID, task.Text)
		fmt.Fprintf(&b, "当前%s已被主持公开讲出：%v\n", taskWord, taskPubliclyIntroduced)
	}
	fmt.Fprintf(&b, "短反应窗口：enabled=%v open=%v used_turns=%d max_turns=%d\n", scene.Reaction.Enabled, window.Open, window.UsedTurns, window.MaxTurns)
	if len(thinkHistory) > 0 {
		b.WriteString("\n历史脑内想法：\n")
		for _, th := range thinkHistory {
			fmt.Fprintf(&b, "- %s\n", th)
		}
	}
	b.WriteString("\n相关记忆：\n")
	for _, mem := range memories {
		fmt.Fprintf(&b, "- topics=%s emotion=%s salience=%.2f source=%s: %s\n", strings.Join(mem.Topics, ","), mem.Emotion, mem.Salience, mem.Source, mem.Text)
	}
	b.WriteString("\n公共发言日志：\n")
	for _, event := range tailEvents(log, 8) {
		fmt.Fprintf(&b, "%02d %s(%s): %s\n", event.Tick, event.Speaker, event.Kind, event.Text)
	}
	if !agent.Moderator {
		b.WriteString("\n进度约束：只把公共发言日志里已经说出的内容当作角色已知内容。")
		if task != nil && !taskPubliclyIntroduced {
			fmt.Fprintf(&b, "当前%s还没被主持公开讲出，不能像已经听过一样复述结论；只能等待、困惑、猜测或写下不确定的想法。", taskWord)
		}
		if scene.TaskPolicy == TaskPolicyLoose {
			b.WriteString("这些关切只是场内压力，不是你必须配合完成的剧情清单；优先跟随人设、记忆和眼前话锋自然反应。")
		}
	}
	if style := strings.TrimSpace(scene.Prompts.ThinkStyle); style != "" {
		fmt.Fprintf(&b, "\n\n任务：写角色脑内一闪而过的短想法，不是正式发言。summary %s", style)
	} else {
		b.WriteString("\n\n任务：写角色脑内一闪而过的短想法，不是正式发言。summary 只要意识流短句/词组，尽量 20 字以内。")
	}
	b.WriteString("输出极短 JSON，不要 markdown。字段：summary, urgency(0-1), should_react。reason 不需要。")
	return b.String()
}

func buildSpeakPrompt(scene *Scene, agent *Agent, task *Task, thought ThinkOutput, log []Event, window ReactionWindow, activeStates []string, taskPubliclyIntroduced bool, publicTurnsInTask int, totalPublicTurnsInTask int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "你是发言门控和改写器。角色：%s / %s。\n", agent.Name, agent.Role)
	fmt.Fprintf(&b, "场景 topic：%s。短反应窗口：enabled=%v open=%v used_turns=%d max_turns=%d。\n", scene.Topic, scene.Reaction.Enabled, window.Open, window.UsedTurns, window.MaxTurns)
	taskWord := defaultTaskWord(scene)
	canControlTask := agent.Moderator || (agent.ID == "ximen" && task != nil && task.ID == "ximen-decides")
	if !agent.Moderator {
		fmt.Fprintf(&b, "本角色当前%s已公开发言次数：%d\n", taskWord, publicTurnsInTask)
	}
	if canControlTask && task != nil && scene.TaskPolicy == TaskPolicyLoose {
		fmt.Fprintf(&b, "当前关切已产生公开回应次数：%d\n", totalPublicTurnsInTask)
	}
	if canControlTask && task != nil && scene.TaskPolicy != TaskPolicyLoose {
		fmt.Fprintf(&b, "当前%s已产生公开回应次数：%d\n", taskWord, totalPublicTurnsInTask)
	}
	if len(activeStates) > 0 {
		fmt.Fprintf(&b, "其他角色状态：%s\n", strings.Join(activeStates, ", "))
	}
	if rules := addressRules(scene, agent); rules != "" {
		fmt.Fprintf(&b, "称呼规则：%s\n", rules)
	}
	if task != nil {
		fmt.Fprintf(&b, "%s：%s - %s\n", taskContextLabel(scene), task.ID, task.Text)
		fmt.Fprintf(&b, "当前%s已被主持公开讲出：%v\n", taskWord, taskPubliclyIntroduced)
		if canControlTask && scene.TaskPolicy != TaskPolicyLoose {
			if next := nextTaskAfter(scene, task); next != nil {
				fmt.Fprintf(&b, "下一%s：%s - %s\n", taskWord, next.ID, next.Text)
				fmt.Fprintf(&b, "完成当前%s后只能衔接到这个下一%s；不要口头跳到其他清单项。\n", taskWord, taskWord)
			} else {
				fmt.Fprintf(&b, "当前%s是最后一个清单项；完成后不要自行编造新的%s。\n", taskWord, taskWord)
			}
		}
	}
	fmt.Fprintf(&b, "上次短想法：%s\n建议发言：%v urgency=%.2f\n", thought.Summary, thought.ShouldReact, thought.Urgency)
	b.WriteString("最新公共日志：\n")
	for _, event := range tailEvents(log, 8) {
		fmt.Fprintf(&b, "%02d %s(%s): %s\n", event.Tick, event.Speaker, event.Kind, event.Text)
	}

	if canControlTask {
		if rules := strings.TrimSpace(scene.Prompts.ModeratorSpeakRules); rules != "" {
			fmt.Fprintf(&b, "\n主持规则：%s\n", rules)
		}
		if stop := strings.TrimSpace(scene.Prompts.StopRule); stop != "" {
			fmt.Fprintf(&b, "\n停止条件：%s\n", stop)
		}
	} else {
		if rules := strings.TrimSpace(scene.Prompts.ParticipantSpeakRules); rules != "" {
			fmt.Fprintf(&b, "\n参与者规则：%s\n", rules)
		}
	}

	b.WriteString("\n当前状态补充：")
	if !agent.Moderator && !window.Open {
		b.WriteString("当前短反应窗口已关闭，不能公开说话打断。如需表达，只能使用私有行为。")
	} else if !agent.Moderator && window.Open {
		b.WriteString("当前短反应窗口开放中，有具体疑问或联想时可以发言。")
	}
	if agent.Moderator && window.Open {
		b.WriteString("当前短反应窗口开放中，等待参与者回应，不要抢话。")
	}
	b.WriteString("若其他角色状态是“说”（准备发言），应保持沉默（即 action: silence）。别人 thinking 不阻塞你说话。\n")

	b.WriteString("\n输出格式：第一行 CTRL JSON，空一行，再写 TEXT。")
	var actions []string
	actions = append(actions, "speak", "silence")
	for _, a := range scene.Prompts.PrivateActions {
		actions = append(actions, a.ID)
	}
	fmt.Fprintf(&b, "CTRL 只含 action(%s), reason(10个汉字以内), reaction_window{action,max_turns}", strings.Join(actions, "/"))
	if canControlTask {
		b.WriteString(", stay_on_task, task_status(continue/complete), complete_task")
	}
	b.WriteString("。TEXT 直接写正文：speak 时只写台词，不要人名冒号、括号 RP 或舞台提示；")
	for i, a := range scene.Prompts.PrivateActions {
		if i > 0 {
			b.WriteString("、")
		}
		fmt.Fprintf(&b, "%s 时只写%s的内容", a.ID, a.Label)
	}
	b.WriteString("，不要对话式复述。")

	if len(scene.Prompts.PrivateActions) > 0 {
		b.WriteString("\n可用私有行为：")
		for i, action := range scene.Prompts.PrivateActions {
			if i > 0 {
				b.WriteString("、")
			}
			fmt.Fprintf(&b, "%s(%s)", action.ID, action.Label)
		}
	}

	if canControlTask {
		b.WriteString("\n你可以输出 yield_floor_ms (如 4000) 表示讲完后让出发言权。")
		b.WriteString("只有当前事项已经真的达成时，才允许 task_status:\"complete\" 或 complete_task:true；否则必须保持 task_status:\"continue\"。")
		b.WriteString("如果你的正文说了“讲清楚了”“这一块过掉”“进入下一小节”“接下来讲下一项”等收束或转场意思，CTRL 必须同时写 task_status:\"complete\" 或 complete_task:true，并且 reaction_window 必须是 action:none max_turns:0；不能一边口头转场一边保持 continue 或打开当前事项反应窗口。")
		b.WriteString("反过来，如果 CTRL 仍是 task_status:\"continue\"，正文禁止出现“过掉”“讲清楚了”“进入下一”“接下来讲”等转场措辞。")
		if scene.TaskPolicy != TaskPolicyLoose && totalPublicTurnsInTask >= 6 {
			fmt.Fprintf(&b, "当前%s公开回应已经达到 %d 次；除非出现真正阻塞理解或决策的新信息，本次必须收束当前%s并设置 task_status:\"complete\" 或 complete_task:true，reaction_window action:none max_turns:0。\n", taskWord, totalPublicTurnsInTask, taskWord)
		}
		if scene.TaskPolicy == TaskPolicyLoose {
			b.WriteString("当前 task 是场内关切，不是固定剧情步骤；不要为了完成清单而替角色下结论。")
			b.WriteString("如果当前关切已经盘问充分但还不能定论，可以设置 shift_focus:true，转向新的线索、人物或关切。")
			if totalPublicTurnsInTask >= 8 {
				b.WriteString("当前关切公开回应已经很多，除非出现全新信息，否则应设置 shift_focus:true 转向。")
			}
		}
		if window.Open == false && task != nil && scene.Reaction.Enabled {
			b.WriteString("完成一个可反应片段后，在 reaction_window 中 action: open 开启短反应窗口；停留补讲时用 action:none max_turns:0。")
		}
	}

	return b.String()
}

func parseJSON[T any](raw string, fallback T) T {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start >= 0 && end > start {
		raw = raw[start : end+1]
	}
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return fallback
	}
	return out
}

func nextTaskAfter(scene *Scene, task *Task) *Task {
	if scene == nil || task == nil {
		return nil
	}
	for i := range scene.Tasks {
		if scene.Tasks[i].ID == task.ID {
			for j := i + 1; j < len(scene.Tasks); j++ {
				if !scene.Tasks[j].Complete && !scene.Tasks[j].Shifted {
					return &scene.Tasks[j]
				}
			}
			return nil
		}
	}
	return nil
}

func parseSpeakOutput(raw string, fallback SpeakOutput) SpeakOutput {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "CTRL ") || strings.HasPrefix(trimmed, "CTRL:") {
		line, text, _ := strings.Cut(trimmed, "\n")
		ctrl := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "CTRL "), "CTRL:"))
		out := parseSpeakJSON(ctrl, fallback)
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "TEXT") {
			text = strings.TrimSpace(strings.TrimPrefix(text, "TEXT"))
		}
		if text != "" {
			out.Text = stripEmbeddedControlText(text)
		}
		return out
	}
	if strings.HasPrefix(trimmed, "CTRL\n") || trimmed == "CTRL" {
		return parseSpeakControlBlock(trimmed, fallback)
	}
	out := parseSpeakJSON(raw, fallback)
	if text := trailingSpeakText(trimmed); text != "" {
		out.Text = stripEmbeddedControlText(text)
	}
	if strings.TrimSpace(out.Text) == "" {
		out.Text = fallback.Text
	}
	return out
}

func stripEmbeddedControlText(text string) string {
	for _, marker := range []string{"\nCTRL\n", "\nCTRL ", "\nCTRL:"} {
		if idx := strings.Index(text, marker); idx >= 0 {
			return strings.TrimSpace(text[:idx])
		}
	}
	return strings.TrimSpace(text)
}

func parseSpeakControlBlock(raw string, fallback SpeakOutput) SpeakOutput {
	ctrl, text, ok := strings.Cut(raw, "\n\n")
	if !ok {
		ctrl = raw
	}
	if strings.Contains(ctrl, "{") {
		out := parseSpeakJSON(ctrl, fallback)
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "TEXT") {
			text = strings.TrimSpace(strings.TrimPrefix(text, "TEXT"))
		}
		if text != "" {
			out.Text = stripEmbeddedControlText(text)
		}
		return out
	}
	out := fallback
	for _, line := range strings.Split(ctrl, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "CTRL" {
			continue
		}
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "action":
			out.Action = value
		case "reason":
			out.Reason = value
		case "task_status":
			out.TaskStatus = value
		case "complete_task":
			out.CompleteTask = value == "true"
		case "stay_on_task":
			out.StayOnTask = value == "true"
		case "shift_focus":
			out.ShiftFocus = value == "true"
		case "yield_floor_ms":
			fmt.Sscanf(value, "%d", &out.YieldFloorMS)
		case "delay_next_think_ms":
			fmt.Sscanf(value, "%d", &out.DelayNextThinkMS)
		case "reaction_window", "reaction":
			out.Reaction = parseInlineReaction(value, out.Reaction)
		}
	}
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "TEXT:")
	text = strings.TrimPrefix(text, "TEXT")
	text = strings.TrimSpace(text)
	if text != "" {
		out.Text = stripEmbeddedControlText(text)
	}
	return out
}

func parseInlineReaction(raw string, fallback ReactionOutput) ReactionOutput {
	out := fallback
	parts := strings.Fields(strings.ReplaceAll(raw, ":", " "))
	for i := 0; i+1 < len(parts); i += 2 {
		switch parts[i] {
		case "action":
			out.Action = parts[i+1]
		case "max_turns":
			fmt.Sscanf(parts[i+1], "%d", &out.MaxTurns)
		}
	}
	return out
}

func parseSpeakJSON(raw string, fallback SpeakOutput) SpeakOutput {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start >= 0 && end > start {
		raw = raw[start : end+1]
	}
	out := fallback
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return fallback
	}
	return out
}

func trailingSpeakText(raw string) string {
	end := strings.LastIndex(raw, "}")
	if end < 0 || end+1 >= len(raw) {
		return ""
	}
	text := strings.TrimSpace(raw[end+1:])
	text = strings.TrimPrefix(text, "TEXT:")
	text = strings.TrimPrefix(text, "TEXT")
	return strings.TrimSpace(text)
}

func defaultTaskWord(scene *Scene) string {
	if w := strings.TrimSpace(scene.Prompts.TaskWord); w != "" {
		return w
	}
	return "任务"
}

func addressRules(scene *Scene, current *Agent) string {
	if scene == nil {
		return ""
	}
	var rules []string
	for _, agent := range scene.Agents {
		if current != nil && agent.ID == current.ID {
			continue
		}
		if len(agent.Aliases) > 0 {
			rules = append(rules, fmt.Sprintf("%s可称%s", agent.Name, strings.Join(agent.Aliases, "/")))
		}
		if len(agent.ForbiddenAddr) > 0 {
			rules = append(rules, fmt.Sprintf("不要把%s称作%s", agent.Name, strings.Join(agent.ForbiddenAddr, "/")))
		}
	}
	return strings.Join(rules, "；")
}

func taskContextLabel(scene *Scene) string {
	if scene.TaskPolicy == TaskPolicyLoose {
		return "当前场内关切"
	}
	return "当前" + defaultTaskWord(scene)
}

func tailEvents(events []Event, n int) []Event {
	if len(events) <= n {
		return events
	}
	return events[len(events)-n:]
}
