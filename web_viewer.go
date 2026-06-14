package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"time"
)

type webControl struct {
	paused      bool
	showPrivate bool
	interval    time.Duration
	stop        bool
}

type webServer struct {
	rt      *Runtime
	debug   bool
	control webControl
	colors  map[string]string
}

func serveWebViewer(addr string, rt *Runtime, debug bool) error {
	server := &webServer{
		rt:     rt,
		debug:  debug,
		colors: sceneColorMap(rt.Scene),
		control: webControl{
			showPrivate: true,
			interval:    120 * time.Millisecond,
		},
	}
	go server.pumpLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/", server.handleIndex)
	mux.HandleFunc("/state", server.handleState)
	mux.HandleFunc("/control", server.handleControl)

	fmt.Printf("HTML viewer: http://%s\n", addr)
	return http.ListenAndServe(addr, mux)
}

func (s *webServer) pumpLoop() {
	for {
		s.rt.mu.Lock()
		stop := s.control.stop
		paused := s.control.paused
		interval := s.control.interval
		s.rt.mu.Unlock()
		if stop {
			return
		}
		if interval <= 0 {
			interval = 120 * time.Millisecond
		}
		if !paused {
			s.rt.Pump(time.Now())
		}
		time.Sleep(interval)
	}
}

func (s *webServer) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = webPage.Execute(w, map[string]any{"Debug": s.debug})
}

func (s *webServer) handleState(w http.ResponseWriter, _ *http.Request) {
	s.rt.mu.Lock()
	defer s.rt.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(s.snapshot())
}

func (s *webServer) handleControl(w http.ResponseWriter, r *http.Request) {
	action := r.URL.Query().Get("action")
	s.rt.mu.Lock()
	switch action {
	case "toggle_pause":
		s.control.paused = !s.control.paused
	case "toggle_private":
		s.control.showPrivate = !s.control.showPrivate
	case "speed_up":
		s.control.interval = speedUp(s.control.interval)
	case "slow_down":
		s.control.interval = slowDown(s.control.interval)
	case "stop":
		s.control.stop = true
	}
	s.rt.mu.Unlock()
	s.handleState(w, r)
}

func (s *webServer) snapshot() map[string]any {
	tasks := make([]map[string]any, 0, len(s.rt.Scene.Tasks))
	for _, task := range s.rt.Scene.Tasks {
		tasks = append(tasks, map[string]any{
			"id":       task.ID,
			"text":     task.Text,
			"complete": task.Complete,
			"shifted":  task.Shifted,
		})
	}
	events := make([]map[string]any, 0, len(s.rt.Log))
	start := len(s.rt.Log) - 80
	if start < 0 {
		start = 0
	}
	for _, event := range s.rt.Log[start:] {
		events = append(events, map[string]any{
			"id":      event.ID,
			"speaker": event.Speaker,
			"kind":    event.Kind,
			"text":    event.Text,
			"color":   s.speakerColor(event.Speaker),
		})
	}
	agents := make([]map[string]any, 0, len(s.rt.Scene.Agents))
	for _, agent := range s.rt.Scene.Agents {
		mode := AgentListening
		if state := s.rt.AgentStates[agent.ID]; state != nil {
			mode = state.Mode
		}
		summary := "还在观察"
		if thought, ok := s.rt.Thoughts[agent.ID]; ok {
			summary = thought.Summary
			if thought.Error != "" {
				summary = "一时走神"
			}
		}
		agents = append(agents, map[string]any{
			"name":      agent.Name,
			"role":      agent.Role,
			"moderator": agent.Moderator,
			"mode":      webAgentMode(mode),
			"summary":   summary,
			"color":     s.speakerColor(agent.Name),
		})
	}
	privateEvents := []map[string]any{}
	if s.control.showPrivate {
		start := len(s.rt.PrivateEvents) - 20
		if start < 0 {
			start = 0
		}
		for _, event := range s.rt.PrivateEvents[start:] {
			privateEvents = append(privateEvents, map[string]any{
				"agent": event.Agent,
				"kind":  event.ActionType,
				"text":  event.Text,
				"color": s.speakerColor(event.Agent),
			})
		}
	}
	return map[string]any{
		"title":        s.rt.Scene.Title,
		"topic":        s.rt.Scene.Topic,
		"task_policy":  s.rt.Scene.TaskPolicy,
		"tasks":        tasks,
		"events":       events,
		"agents":       agents,
		"private":      privateEvents,
		"paused":       s.control.paused,
		"show_private": s.control.showPrivate,
		"speed":        speedLabel(s.control.interval),
		"done":         s.rt.Done,
		"debug":        s.debug,
	}
}

func sceneColorMap(scene *Scene) map[string]string {
	palette := []string{
		"#2f6f73",
		"#8a5a9e",
		"#b05a3c",
		"#4f6fb3",
		"#7a6a2f",
		"#9a4f72",
		"#3f7f52",
		"#7b5a39",
	}
	colors := make(map[string]string, len(scene.Agents))
	for i, agent := range scene.Agents {
		colors[agent.Name] = palette[i%len(palette)]
	}
	return colors
}

func (s *webServer) speakerColor(name string) string {
	if color := s.colors[name]; color != "" {
		return color
	}
	return "#6d6860"
}

func webAgentMode(mode AgentMode) string {
	switch mode {
	case AgentThinking:
		return "thinking"
	case AgentSpeakGate, AgentAwaitingArbiter:
		return "speaking"
	case AgentCooldown:
		return "cooldown"
	case AgentError:
		return "error"
	default:
		return "listening"
	}
}

var webPage = template.Must(template.New("viewer").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>RP Rapid Proto</title>
<style>
body{margin:0;font-family:Inter,ui-sans-serif,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;background:#f4f5f2;color:#24201c}
header{position:sticky;top:0;background:rgba(255,255,252,.94);border-bottom:1px solid #ddd8cc;padding:14px 20px;z-index:2;backdrop-filter:blur(10px)}
h1{font-size:20px;margin:0 0 4px}.topic{font-size:13px;color:#6d6860;max-width:980px}
.bar{display:flex;gap:8px;align-items:center;margin-top:11px;flex-wrap:wrap}
button{border:1px solid #c9c4b8;background:#fff;border-radius:6px;padding:6px 11px;cursor:pointer;color:#28231f}
button:hover{background:#f0f2ec}.status{font-size:13px;color:#6d6860}
main{display:grid;grid-template-columns:minmax(0,1fr) 340px;gap:16px;padding:16px}
section{background:#fffefb;border:1px solid #dedbd2;border-radius:8px;padding:12px;box-shadow:0 1px 2px rgba(30,24,18,.04)}
.tasks{display:flex;gap:8px;flex-wrap:wrap;margin-bottom:10px}.task{border:1px solid #d1ccc0;border-radius:6px;padding:5px 8px;font-size:13px;background:#fff}.shifted{background:#eef3ff}.done{background:#e8f4ea;border-color:#bad8c0}
.log{height:calc(100vh - 245px);overflow:auto;padding-right:4px}.line{display:grid;grid-template-columns:42px 88px minmax(0,1fr);gap:10px;padding:9px 8px;border-bottom:1px solid #eeeae0;border-left:3px solid var(--speaker-color);background:linear-gradient(90deg,var(--speaker-bg),transparent 72%)}.line:first-child{border-top:1px solid #eeeae0}.speaker{font-weight:700;color:var(--speaker-color);white-space:nowrap}.text{line-height:1.58}
.agents{display:flex;flex-direction:column;gap:10px}.agent{border:1px solid #ebe6db;border-left:4px solid var(--speaker-color);border-radius:7px;padding:9px 10px;background:#fff}.agent .name{font-weight:700;color:var(--speaker-color)}.agent .mode{font-size:12px;color:#777067;margin-top:2px}.summary{font-size:13px;line-height:1.45;color:#4e4942;margin-top:5px}
.private{margin-top:12px}.private h3{font-size:15px;margin:0 0 8px}.private #private{max-height:260px;overflow:auto;padding-right:4px}.private .item{font-size:13px;line-height:1.45;border-top:1px solid #eeeae0;padding:8px 0}.private b{color:var(--speaker-color)}.empty{font-size:13px;color:#777067;padding:8px 0}
@media(max-width:860px){main{grid-template-columns:1fr}.log{height:auto;max-height:55vh}}
</style>
</head>
<body>
<header>
  <h1 id="title">RP Rapid Proto</h1>
  <div class="topic" id="topic"></div>
  <div class="bar">
    <button onclick="send('toggle_pause')">Pause / Resume</button>
    <button onclick="send('toggle_private')">Inner Voices</button>
    <button onclick="send('stop')">Stop</button>
    <span class="status" id="status"></span>
  </div>
</header>
<main>
  <section>
    <div class="tasks" id="tasks"></div>
    <div class="log" id="log"></div>
  </section>
  <aside>
    <section><div class="agents" id="agents"></div></section>
    <section class="private"><h3>各人心里</h3><div id="private"></div></section>
  </aside>
</main>
<script>
async function send(action){ await fetch('/control?action='+action,{method:'POST'}); await load(); }
async function load(){
  const r=await fetch('/state'); const s=await r.json();
  title.textContent=s.title; topic.textContent=s.topic;
  status.textContent=(s.done?'done':s.paused?'paused':'running')+' · '+(s.show_private?'inner on':'inner off');
  tasks.innerHTML=s.tasks.map(t=>'<span class="task '+(t.complete?'done':t.shifted?'shifted':'')+'">'+(t.complete?'[x] ':t.shifted?'[>] ':'[ ] ')+t.id+'</span>').join('');
  log.innerHTML=s.events.map(e=>'<div class="line" style="'+colorStyle(e.color)+'"><span>'+String(e.id).padStart(2,'0')+'</span><span class="speaker">'+esc(e.speaker)+'</span><span class="text">'+esc(e.text)+'</span></div>').join('');
  log.scrollTop=log.scrollHeight;
  agents.innerHTML=s.agents.map(a=>'<div class="agent" style="'+colorStyle(a.color)+'"><div class="name">'+esc(a.name)+(a.moderator?' *':'')+'</div><div class="mode">'+esc(a.role)+' · '+esc(a.mode)+'</div><div class="summary">'+esc(a.summary)+'</div></div>').join('');
  if(!s.show_private){
    private.innerHTML='<div class="empty">Inner voices hidden</div>';
  }else{
    private.innerHTML=(s.private||[]).map(p=>'<div class="item" style="'+colorStyle(p.color)+'"><b>'+esc(p.agent)+'</b> '+esc(p.text)+'</div>').join('') || '<div class="empty">No inner voices yet</div>';
  }
}
function colorStyle(color){return '--speaker-color:'+esc(color)+';--speaker-bg:'+hexToRgba(color,.08);}
function hexToRgba(hex,a){const m=String(hex).match(/^#?([0-9a-f]{6})$/i);if(!m)return 'rgba(0,0,0,.05)';const n=parseInt(m[1],16);return 'rgba('+((n>>16)&255)+','+((n>>8)&255)+','+(n&255)+','+a+')';}
function esc(v){return String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));}
setInterval(load,1000); load();
</script>
</body>
</html>`))
