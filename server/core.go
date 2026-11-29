//go:build !lib || lib

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func logf(format string, a ...interface{}) {
	fmt.Printf(format+"\n", a...)
}

func shellPath() string {
	cands := []string{"/var/jb/usr/bin/sh", "/var/jb/bin/sh", "/bin/sh", "/usr/bin/sh"}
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
			out = append(out, []byte("\n[exec error] "+err.Error())...)
		}
	}
	return string(out), code
}

var extraRoutes func(*http.ServeMux)

func serve(port int) error {
	mux := http.NewServeMux()
	registerFS(mux)
	if extraRoutes != nil {
		extraRoutes(mux)
	}

	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		host, _ := os.Hostname()
		tools := map[string]string{}
		for _, t := range []string{"simulatetouch", "screencapture", "uiopen", "activator", "pbcopy"} {
			if p, err := exec.LookPath(t); err == nil {
				tools[t] = p
			} else {
				tools[t] = ""
			}
		}
		uid := os.Getuid()
		resp := map[string]interface{}{
			"host": host, "goos": runtime.GOOS, "goarch": runtime.GOARCH,
			"shell": shellPath(), "tools": tools, "uid": uid,
			"mode": map[bool]string{true: "daemon(root)", false: "inline(sandboxed)"}[uid == 0],
			"time": time.Now().Format(time.RFC3339),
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
			"output": out, "code": code, "ms": time.Since(start).Milliseconds(),
		})
	})

	mux.HandleFunc("/api/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct{ Key string `json:"key"` }
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
			json.Unmarshal(b, &req)
			if err := saveKey(req.Key); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"ok": "1"})
			return
		}
		k := loadKey()
		has := "0"
		if k != "" {
			has = "1"
		}
		json.NewEncoder(w).Encode(map[string]string{"has": has, "tail": lastN(k, 4)})
	})

	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var req struct {
			Messages []ChatMsg `json:"messages"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		key := loadKey()
		if key == "" {
			http.Error(w, "未配置 DeepSeek API Key", 428)
			return
		}
		msgs, trace := runAgent(key, req.Messages)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"messages": msgs, "trace": trace})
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
	logf("dsh-ios listening on %s uid=%d", addr, os.Getuid())
	return http.Serve(ln, mux)
}

//go:embed index.html
var indexHTML string

func lastN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

var _ = strings.TrimSpace
