# RP Rapid Proto

一个多角色 RP 平台：花两倍的API，等待一倍的时间，得到两倍的“活人感”

## 核心

- Agent 会先根据人设、记忆和场面产生 **think**（意识流短句）
- Agent 在 think 后以及事件驱动后能 **speak**（说话） 或 **note**（看板/笔记）
- speak **gate** 可以观察场面，决定保持缄默，或改成 note
- **runtime** 兜底，门控说话人数，维护各 Agent 状态（作为所有 Agent 的“视觉观察”）
- **流水线**跑起来后，think 延时被掩盖，只需要等待 speak 的延时，就能得到更有“人味”的回答

## 场景

- 主持（推荐）
	- 会议、教室...
	- reaction window 工具对创作者在 xml 里选择的**主持人**开放，runtime 会辅助控场
	- 主持人操作 task 看板，提醒自己推进任务，更新任务
- 闲聊
	- 散步、唠嗑...
	- 所有 Agent 之间平等，仍可以配置 task，但推进更缓慢（>60秒/个）未来版本会加入用户参与
	
> 并发 Agent 较少（<3个）时，流水线对 think 延迟的缓冲可能会导致可感延时（从2秒变为4秒）

```mermaid
flowchart TD
  A["XML 场景"] --> B["加载角色 / 记忆 / 任务 / 规则"]
  B --> C["Runtime 调度器"]
  C --> D["并发 Think<br/>短心声 + 记忆命中"]
  D --> E["Speak Gate<br/>是否该公开说话"]
  E --> F{"动作类型"}
  F -->|"speak"| G["公共时间线"]
  F -->|"note / inner / aside / observe"| H["私人心声"]
  G --> I["任务推进<br/>complete / stay / shift"]
  H --> C
  I --> C
  G --> J["HTML Viewer / 日志"]
  H --> J
```

## 功能

- **并发思考**：每个角色按自己的节奏理解现场，而不是固定回合制。
- **Think-Speak 分离**：先有短心声，再决定是否公开说话。
- **记忆触发**：角色会因为关键词、话题等想起自己的经历（按需加载.md，类似skills的思路）。
- **共识任务**：适合课堂、会议、审问、剧情节点等需要节奏的场景。
- **反应窗口**：主持者讲完一段后，可以只开放 1 轮短反应，避免配角接管节奏。
- HTML 前端：公共发言、人物状态、心声、任务进度
- 结构化日志：每次运行保存 JSONL（事务）、timeline（便于人类阅读的纯回复日志） 和原始模型响应

## 示例场景

- `scene_jpm.xml`：《金镯子风波》。金瓶梅宅斗场景，吴月娘主持查金镯子，角色有大量私有记忆和算盘。

<img src="https://i.ibb.co/KzWX72Rc/JPM.png" width=500>

[运行日志](docs/jpm.timeline.md)

- `scene_aes.xml`：《晚自习里的 AES 第一课》。教学场景，林老师按小节推进，学生只在短窗口里提问或联想。

<img src="https://i.ibb.co/sv1921Pc/AES.png" width=500>

[运行日志](docs/aes.timeline.md)

[给场景创作者的教程](#xml-场景教程)

## 运行

先准备 `.env`：

```powershell
DEEPSEEK_API_KEY=...
DEEPSEEK_BASE_URL=https://api.deepseek.com
DEEPSEEK_API_MODEL_FAST=...
DEEPSEEK_API_MODEL_SMART=...
```

安装依赖并启动默认 HTML 体验：

```powershell
go mod tidy
go run . --web --scene <xml名字> --addr <localhost端口>
```

打开浏览器访问：

```text
http://127.0.0.1:8787
# 或刚才指定的端口
```

## 页面操作

- `Pause / Resume`：暂停或继续
- `Inner Voices`：显示或隐藏心声
- `Stop`：停止

## 常用命令

```powershell
# 原生 HTML 观看端
go run . --web

# 指定场景
go run . --web --scene scene_aes.xml

# 指定场景和端口
go run . --web --scene scene_aes.xml --addr 127.0.0.1:8790

# 非交互跑一段，并打印时间线
go run . --run --duration 30s --scene scene_aes.xml

# 长跑验收
go run . --run --duration 2m --scene scene_jpm.xml

# 旧 TUI
go run .

# 开发调试时显示日志路径
go run . --web --debug
```

运行日志默认写到：

- `logs/run.jsonl`
- `logs/run.timeline.md`
- `logs/each-llm-response-do-not-open-to-save-tokens/`

## XML 场景教程

一个场景文件就是一个 `<scene>`。推荐从 `scene_aes.xml` 复制一份改，因为它结构短、节奏清楚。

最小骨架：

```xml
<scene id="my-scene" title="我的场景" task-policy="strict">
  <setting>场景发生在哪里，现在是什么局面。</setting>
  <topic>这场对话眼下围绕什么问题。</topic>

  <reaction-window enabled="true" default-max-turns="1" target-roles="student" />
  <scheduler think-interval-ms="8000" think-jitter-ms="1500" max-concurrent-thinks="4" speaker-cooldown-ms="2500" start-agents="host" />

  <initial-state>
    <start agent="host" />
  </initial-state>

  <tasks>
    <task id="first">第一个要推进或讲清的事项</task>
  </tasks>

  <agents>
    <agent id="host" name="主持者" role="teacher" moderator="true" task-authority="true" floor-priority="1.0">
      <public>别人能看出来的人设和说话方式。</public>
      <private>只有角色自己知道的倾向、顾虑和目标。</private>
      <memory topics="first,example" emotion="steady" salience="0.8" trigger-words="关键词,例子">一段会被触发的个人记忆。</memory>
    </agent>
  </agents>

  <scene-prompts>
    <task-word>小节</task-word>
    <public-label>大厅</public-label>
    <private-label>各人心里</private-label>
    <think-style>最多 20 个字的意识流短句，不要长段推理。</think-style>
    <stop-rule>不要自行宣布结束，除非所有任务都完成了。</stop-rule>
    <moderator-speak-rules>主持者如何推进任务、何时 complete。</moderator-speak-rules>
    <participant-speak-rules>参与者何时说话、何时只记下或沉默。</participant-speak-rules>
    <private-actions>
      <action id="note" label="心里记下" />
    </private-actions>
  </scene-prompts>
</scene>
```

### scene 属性

- `id`：场景唯一 ID。
- `title`：页面和日志里显示的标题。
- `task-policy`：任务策略。空值默认 `strict`。

`strict` 适合课堂、会议、审问、调查、流程演示：任务会按顺序推进，完成后场景可以结束。

`loose` 适合生活 RP：任务更像“场内关切”，可以转移焦点，不一定逐项打勾。当前分享版建议先用 `strict`。

### setting 和 topic

- `<setting>` 写当前现场、地点、背景、谁在场。
- `<topic>` 写此刻真正要围绕的矛盾或主题。

不要把所有剧情都写成大纲。背景给够，后续让 agent 根据记忆和现场反应自然展开。

### reaction-window

```xml
<reaction-window enabled="true" default-max-turns="1" target-roles="student,妾室,仆从" />
```

- `enabled`：是否允许主持者打开短反应窗口。
- `default-max-turns`：默认允许几次参与者短反应。课堂场景建议 `1`。
- `target-roles`：哪些角色类型能在窗口里接话，用英文逗号分隔。

这个机制用于“一边听一边想”：主持者推进主线，参与者只在窗口里短问、短联想、短吐槽。

### scheduler

```xml
<scheduler think-interval-ms="8000" think-jitter-ms="1500" max-concurrent-thinks="4" speaker-cooldown-ms="2500" start-agents="lin" />
```

- `think-interval-ms`：角色多久产生一次新思考。
- `think-jitter-ms`：给思考时间加一点错峰，避免所有人同时想。
- `max-concurrent-thinks`：最多几个角色同时思考。
- `speaker-cooldown-ms`：同一角色发言后的冷却时间。
- `start-agents`：开场优先启动哪些角色。通常填主持者。

### tasks

```xml
<tasks>
  <task id="sbox">讲清楚 S-box 的核心作用</task>
  <task id="mix-columns">讲清楚 MixColumns 的扩散作用</task>
</tasks>
```

任务是场景能不能走完的关键。不要写太细，也不要写成完整剧本。推荐每个任务代表一个“可判断是否完成”的小目标。

主持者或有 `task-authority="true"` 的角色可以在发言 CTRL 里设置：

- `task_status:"complete"` 或 `complete_task:true`：完成当前任务。
- `stay_on_task:true`：暂时停在当前任务。
- `reaction_window`：控制是否开放短反应。

### agents

```xml
<agent id="lin" name="林老师" role="teacher" moderator="true" task-authority="true" floor-priority="1.0">
  <public>公开人设：别人能观察到的身份、语气、行为习惯。</public>
  <private>私有人设：真实动机、顾虑、偏见、盘算。</private>
  <memory topics="sbox,substitution" emotion="careful" salience="0.8" trigger-words="替换,S-box,暗号">具体记忆文本。</memory>
</agent>
```

常用属性：

- `id`：内部引用 ID，必须唯一。
- `name`：显示名。
- `role`：角色类型，会被反应窗口匹配。
- `moderator="true"`：主持者，适合老师、会议主持、正室、审问者。
- `task-authority="true"`：允许推进或完成任务。
- `floor-priority`：发言权优先级，主持者通常高一些。
- `aliases`：别人可以怎么称呼这个角色。
- `forbidden-addresses`：禁止叫错的称呼，用来避免“五姐/六姐”这类混淆。

### memory

记忆是角色像人的关键。它不应该只是设定摘要，而应该是具体经历。

```xml
<memory topics="钥匙,锁,密钥" emotion="skeptical" salience="0.84" trigger-words="钥匙,锁,齿形,密钥">我修过一次自行车锁，钥匙齿形差一点就完全打不开。</memory>
```

- `topics`：记忆属于哪些主题。
- `emotion`：这段记忆的情绪底色。
- `salience`：显著性，通常 `0.3` 到 `0.9`。
- `trigger-words`：公共对话中出现这些词时更容易想起。

`<loose-memories>` 可以把额外记忆放在 agent 外面：

```xml
<loose-memories>
  <memory agent="lin" topics="教学,白板" emotion="careful" salience="0.7" trigger-words="白板,术语">额外记忆。</memory>
</loose-memories>
```

### scene-prompts

创作者真正要控制的风格和规则有：

- `<task-word>`：把任务叫成什么，比如“小节”“要查清的事”。
- `<public-label>`：公共区名字，比如“大厅”“上房”。
- `<private-label>`：心声区名字。
- `<think-style>`：心声风格。推荐强约束为短句，否则会浪费 token。
- `<stop-rule>`：防止角色提前宣布完结。
- `<moderator-speak-rules>`：主持者推进节奏、完成任务、控制反应窗口。
- `<participant-speak-rules>`：参与者何时公开说话，何时只心里反应。
- `<private-actions>`：允许的私有动作，比如 `note`、`inner`、`aside`、`observe`。

课堂类场景建议在主持者规则里写清楚：

```text
每个小节默认主讲 1 次，再允许最多 1 次学生短反应。
达到完成标准后必须 complete 当前小节。
好问题先简明回答，再继续推进，不要让追问接管课堂。
```

生活 RP 建议写清楚：

```text
公开发言要短，通常 1-2 句。
私人心声像一闪念，不要长篇独白。
主持者只做阶段性定性，不要把第一件事审成完整长案。
```

## 写新场景的建议

1. 先定场景类型：课堂 / 会议 / 调查用 `strict`；纯生活闲聊再考虑 `loose`。
2. 只写 3-6 个任务，每个任务能在 1-3 次主持发言里推进。
3. 每个角色写公开人设、私有动机和 3-8 条具体记忆。
4. 主持者必须有 `moderator="true"` 和 `task-authority="true"`。
5. 心声一定要短，优先写在 `<think-style>`，不要让每个角色各自发挥成长篇 RP。
6. 如果有容易叫错的称呼，写 `aliases` 和 `forbidden-addresses`。
7. 分享前用 `go run . --run --duration 2m --scene your_scene.xml` 看 timeline，确认能推进到结尾。
