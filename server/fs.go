package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type fsEntry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
	Mod   string `json:"mod"`
}

func homeDir() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	d, _ := os.UserHomeDir()
	return d
}

// 把用户给的相对路径限制在 base 之内，防目录穿越
func isRootMode() bool {
	return os.Geteuid() == 0
}

// safeJoin：沙盒模式限制在 base 内；root 守护进程模式放开全盘
func safeJoin(base, p string) (string, bool) {
	if p == "" {
		p = "/"
	}
	clean := filepath.Clean("/" + p)
	if isRootMode() {
		return clean, true
	}
	full := filepath.Join(base, clean)
	if full != base && !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return "", false
	}
	return full, true
}

func registerFS(mux *http.ServeMux) {
	root := homeDir()

	mux.HandleFunc("/api/fs/root", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"root": root})
	})

	mux.HandleFunc("/api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Query().Get("path")
		full, ok := safeJoin(root, rel)
		if !ok {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		ents, err := os.ReadDir(full)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		out := make([]fsEntry, 0, len(ents))
		for _, e := range ents {
			info, _ := e.Info()
			it := fsEntry{Name: e.Name(), IsDir: e.IsDir()}
			if info != nil {
				it.Size = info.Size()
				it.Mod = info.ModTime().Format("01-02 15:04")
			}
			out = append(out, it)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].IsDir != out[j].IsDir {
				return out[i].IsDir
			}
			return out[i].Name < out[j].Name
		})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"path": rel, "entries": out})
	})

	mux.HandleFunc("/api/fs/read", func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Query().Get("path")
		full, ok := safeJoin(root, rel)
		if !ok {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		st, err := os.Stat(full)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		if st.Size() > 8<<20 {
			http.Error(w, "file too large (>8MB), use download", 413)
			return
		}
		b, err := os.ReadFile(full)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"path": rel, "size": len(b), "content": string(b),
		})
	})

	mux.HandleFunc("/api/fs/write", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var req struct {
			Path    string `json:"path"`
			Content string `json:"content"`
			Append  bool   `json:"append"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		full, ok := safeJoin(root, req.Path)
		if !ok {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		os.MkdirAll(filepath.Dir(full), 0755)
		flag := os.O_CREATE | os.O_WRONLY
		if req.Append {
			flag |= os.O_APPEND
		} else {
			flag |= os.O_TRUNC
		}
		f, err := os.OpenFile(full, flag, 0644)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		n, _ := f.WriteString(req.Content)
		f.Close()
		json.NewEncoder(w).Encode(map[string]interface{}{"written": n, "path": req.Path})
	})

	mux.HandleFunc("/api/fs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Path string `json:"path"` }
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		json.Unmarshal(b, &req)
		full, ok := safeJoin(root, req.Path)
		if !ok {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		if err := os.MkdirAll(full, 0755); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ok": "1"})
	})

	mux.HandleFunc("/api/fs/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
			Dir  bool   `json:"dir"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		json.Unmarshal(b, &req)
		full, ok := safeJoin(root, req.Path)
		if !ok || full == root {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		var err error
		if req.Dir {
			err = os.RemoveAll(full)
		} else {
			err = os.Remove(full)
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ok": "1"})
	})

	mux.HandleFunc("/api/fs/download", func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Query().Get("path")
		full, ok := safeJoin(root, rel)
		if !ok {
			http.Error(w, "path out of sandbox", 403)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=\""+filepath.Base(full)+"\"")
		http.ServeFile(w, r, full)
	})

	mux.HandleFunc("/api/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		dir := r.FormValue("dir")
		base, ok := safeJoin(root, dir)
		if !ok {
			http.Error(w, "dir out of sandbox", 403)
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer file.Close()
		if err := os.MkdirAll(base, 0755); err != nil {
			http.Error(w, "mkdir failed: "+err.Error(), 500)
			return
		}
		dst := filepath.Join(base, filepath.Base(hdr.Filename))
		out, err := os.Create(dst)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		n, _ := io.Copy(out, file)
		out.Close()
		json.NewEncoder(w).Encode(map[string]interface{}{"bytes": n, "path": dst})
	})
}
