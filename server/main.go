package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//export StartDSH
func StartDSH(port C.int) C.int {
	go func() {
		p := int(port)
		if p <= 0 {
			p = 8765
		}
		if err := serve(p); err != nil {
			fmt.Println("serve error:", err)
		}
	}()
	return 0
}

func main() {}

func shellPath() string {
	cands := []string{
		"/var/jb/usr/bin/sh",
		"/var/jb/bin/sh",
		"/bin/sh",
		"/usr/bin/sh",
	}
	for _, p := range cands {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return "/bin/sh"
}

func runShell(cmd string, timeout time.Duration) (string, int) {
	sh := shellPath()
	c := exec.Command(sh, "-c", cmd)
	c.Env = append(os.Environ(),
		"PATH=/var/jb/usr/bin:/var/jb/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME="+os.Getenv("HOME"),
	)
	out, err := c.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	return string(out), code
}

func serve(port int) error {
	mux := http.NewServeMux()

	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		host, _ := os.Hostname()
		tools := map[string]string{}
		for _, t := range []string{"simulatetouch", "screencapture", "uiopen", "activator", "pbcopy"} {
			p, err := exec.LookPath(t)
			if err == nil {
				tools[t] = p
			} else {
				tools[t] = ""
			}
		}
		resp := map[string]interface{}{
			"host":   host,
			"goos":   runtime.GOOS,
			"goarch": runtime.GOARCH,
			"shell":  shellPath(),
			"tools":  tools,
			"time":   time.Now().Format(time.RFC3339),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/exec", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var req struct {
			Cmd     string `json:"cmd"`
			Timeout int    `json:"timeout"`
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		if req.Timeout <= 0 || req.Timeout > 120 {
			req.Timeout = 30
		}
		start := time.Now()
		out, code := runShell(req.Cmd, time.Duration(req.Timeout)*time.Second)
		if len(out) > 64*1024 {
			out = out[:64*1024] + "\n...[truncated]"
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"output": out,
			"code":   code,
			"ms":     time.Since(start).Milliseconds(),
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, indexHTML)
	})

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Println("dsh-ios listening on", addr)
	return http.Serve(ln, mux)
}

var _ = strings.TrimSpace
var _ = strconv.Itoa

const indexHTML = `<!doctype html>
<html lang="zh">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>DSH Mobile</title>
<style>
:root{--bg:#0b0d10;--fg:#e8eaed;--dim:#8b949e;--accent:#4c8dff;--panel:#151a21;--line:#242c37}
*{box-sizing:border-box;-webkit-tap-highlight-color:transparent}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.55 -apple-system,BlinkMacSystemFont,"SF Pro SC","PingFang SC",sans-serif;padding:env(safe-area-inset-top) 0 env(safe-area-inset-bottom)}
header{position:sticky;top:0;background:rgba(11,13,16,.92);backdrop-filter:blur(12px);border-bottom:1px solid var(--line);padding:12px 16px;display:flex;align-items:center;gap:10px;z-index:9}
header b{font-size:16px}
.dot{width:8px;height:8px;border-radius:50%;background:#3fb950;box-shadow:0 0 8px #3fb950}
#status{margin-left:auto;color:var(--dim);font-size:12px}
main{padding:12px 14px 120px;display:flex;flex-direction:column;gap:10px}
.msg{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:10px 12px;white-space:pre-wrap;word-break:break-word;font-size:13.5px}
.msg.me{background:#15233b;border-color:#1d3a63;align-self:flex-end;max-width:88%}
.msg.err{border-color:#5c1f1f;background:#1d1414}
.msg .meta{color:var(--dim);font-size:11px;margin-bottom:4px}
footer{position:fixed;left:0;right:0;bottom:0;background:rgba(11,13,16,.96);backdrop-filter:blur(12px);border-top:1px solid var(--line);padding:10px 12px calc(10px + env(safe-area-inset-bottom));display:flex;gap:8px}
input{flex:1;background:var(--panel);border:1px solid var(--line);border-radius:10px;color:var(--fg);padding:11px 12px;font-size:15px;outline:none}
input:focus{border-color:var(--accent)}
button{background:var(--accent);color:#fff;border:0;border-radius:10px;padding:0 16px;font-size:15px;font-weight:600}
button:disabled{opacity:.5}
</style>
</head>
<body>
<header><span class="dot"></span><b>DSH Mobile</b><span id="status">连接中…</span></header>
<main id="log"></main>
<footer><input id="cmd" placeholder="输入 shell 命令，例如 simulatetouch tap 200 600" autocapitalize="off" autocorrect="off" spellcheck="false"><button id="send">运行</button></footer>
<script>
const log=document.getElementById('log'), st=document.getElementById('status');
function add(text, cls, meta){const d=document.createElement('div');d.className='msg '+(cls||'');if(meta){const m=document.createElement('div');m.className='meta';m.textContent=meta;d.appendChild(m)}d.appendChild(document.createTextNode(text));log.appendChild(d);window.scrollTo(0,document.body.scrollHeight);return d}
async function ping(){try{const r=await fetch('/api/status');const j=await r.json();st.textContent=j.goos+'/'+j.goarch;const bad=Object.entries(j.tools).filter(([k,v])=>!v).map(([k])=>k);if(bad.length)add('缺少工具：'+bad.join(', ')+'（Sileo 里装 simulatetouch / screenshot / uikit-tools / activator）','err','环境检查');}catch(e){st.textContent='离线'}}
async function run(cmd){const d=add(cmd,'me','>');const r=await fetch('/api/exec',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({cmd,timeout:60})});const j=await r.json();add(j.output||'(无输出)',j.code===0?'':'err','exit '+j.code+' · '+j.ms+'ms')}
document.getElementById('send').onclick=async()=>{const i=document.getElementById('cmd');const v=i.value.trim();if(!v)return;i.value='';await run(v)};
document.getElementById('cmd').addEventListener('keydown',e=>{if(e.key==='Enter')document.getElementById('send').click()});
ping();setInterval(ping,5000);
add('DSH 内核已在设备本机运行。这里是它的 shell 通道，可直接调用越狱 CLI 操控手机。','','就绪');
</script>
</body>
</html>`
