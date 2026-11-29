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
	"path/filepath"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

func logf(format string, a ...interface{}) {
	fmt.Printf(format+"\n", a...)
}

// findJBRoot 兼容 RootHide（.jbroot-XXXX 随机目录）、rootless（/var/jb）、rootful（/）
func findJBRoot() string {
	if v := os.Getenv("JBROOT"); v != "" {
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			return strings.TrimRight(v, "/")
		}
	}
	if m, _ := filepath.Glob("/var/containers/Bundle/Application/.jbroot-*"); len(m) > 0 {
		return m[0]
	}
	if st, err := os.Stat("/var/jb"); err == nil && st.IsDir() {
		return "/var/jb"
	}
	return ""
}

func jbBinPath() string {
	r := findJBRoot()
	if r == "" {
		return "/usr/bin:/bin:/usr/sbin:/sbin"
	}
	return r + "/usr/bin:" + r + "/bin:" + r + "/usr/sbin:" + r + "/sbin:/usr/bin:/bin:/usr/sbin:/sbin"
}

func shellPath() string {
	root := findJBRoot()
	var cands []string
	if root != "" {
		cands = append(cands, root+"/usr/bin/sh", root+"/bin/sh", root+"/usr/bin/bash", root+"/bin/bash")
	}
	cands = append(cands, "/var/jb/usr/bin/sh", "/bin/sh", "/usr/bin/sh")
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
		"PATH="+jbBinPath(),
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
			"shell": shellPath(), "jbroot": findJBRoot(), "tools": tools, "uid": uid,
			"mode": map[bool]string{true: "daemon(root)", false: "inline(sandboxed)"}[uid == 0],
			"rootMode": uid == 0,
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

	mux.HandleFunc("/api/armor", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				On bool `json:"on"`
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<12))
			json.Unmarshal(b, &req)
			armorPierce = req.On
			json.NewEncoder(w).Encode(map[string]bool{"on": armorPierce})
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"on": armorPierce})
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

	var lastUI atomic.Value
	lastUI.Store("{}")

	mux.HandleFunc("/api/uiok", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if len(b) > 0 {
			lastUI.Store(string(b))
		}
		w.Write([]byte("ok"))
	})

	mux.HandleFunc("/api/uistatus", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(lastUI.Load().(string)))
	})

	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var req struct {
			Messages []ChatMsg `json:"messages"`
			Model    string    `json:"model"`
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
		msgs, trace := runAgentModel(key, req.Messages, req.Model)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"messages": msgs, "trace": trace})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			override := filepath.Join(homeDir(), "Documents", "index.html")
			if b, err := os.ReadFile(override); err == nil && len(b) > 2000 {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store, must-revalidate")
				w.Write(b)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, indexHTML)
	})

	addr := fmt.Sprintf("0.0.0.0:%d", port)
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
