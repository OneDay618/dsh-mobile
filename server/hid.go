//go:build lib

package main

/*
#include <stdlib.h>
const char *dsh_hid_status(void);
const char *dsh_shot_status(void);
const char *dsh_entitlements_str(void);
int dsh_shot(const char *path);
int dsh_tap(double px, double py);
int dsh_swipe(double x1, double y1, double x2, double y2, int ms);
int dsh_open(const char *bundleID);
int dsh_after(double seconds, const char *cmd);
int dsh_open_url(const char *url);
int dsh_clip_set(const char *s);
const char *dsh_clip_get(void);
int dsh_notify(const char *title, const char *body);
int dsh_vibrate(void);
int dsh_say(const char *text);
const char *dsh_list_apps(void);
const char *dsh_device_info(void);
*/
import "C"

import (
	"encoding/json"
	"os"
	"strconv"
	"path/filepath"
	"io"
	"net/http"
	"unsafe"
)

func init() {
	extraRoutes = registerHID
}

func registerHID(mux *http.ServeMux) {
	mux.HandleFunc("/api/hid", func(w http.ResponseWriter, r *http.Request) {
		st := C.GoString(C.dsh_hid_status())
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": st})
	})

	mux.HandleFunc("/api/tap", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		rc := C.dsh_tap(C.double(req.X), C.double(req.Y))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"rc": int(rc), "status": C.GoString(C.dsh_hid_status()),
		})
	})

	mux.HandleFunc("/api/swipe", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			X1 float64 `json:"x1"`
			Y1 float64 `json:"y1"`
			X2 float64 `json:"x2"`
			Y2 float64 `json:"y2"`
			Ms int     `json:"ms"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		rc := C.dsh_swipe(C.double(req.X1), C.double(req.Y1), C.double(req.X2), C.double(req.Y2), C.int(req.Ms))
		json.NewEncoder(w).Encode(map[string]interface{}{"rc": int(rc)})
	})

	mux.HandleFunc("/api/diag", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"hid":  C.GoString(C.dsh_hid_status()),
			"ents": C.GoString(C.dsh_entitlements_str()),
		})
	})

	mux.HandleFunc("/api/after", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Seconds float64 `json:"seconds"`
			Cmd     string  `json:"cmd"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		cc := C.CString(req.Cmd)
		defer C.free(unsafe.Pointer(cc))
		rc := C.dsh_after(C.double(req.Seconds), cc)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"rc": int(rc), "in": req.Seconds})
	})

	mux.HandleFunc("/api/shot", func(w http.ResponseWriter, r *http.Request) {
		dir := os.TempDir()
		p := filepath.Join(dir, "dsh_shot.png")
		cp := C.CString(p)
		rc := C.dsh_shot(cp)
		C.free(unsafe.Pointer(cp))
		if rc != 0 {
			http.Error(w, "shot failed rc="+itoa(int(rc))+" status="+C.GoString(C.dsh_shot_status()), 500)
			return
		}
		data, err := os.ReadFile(p)
		if err != nil {
			http.Error(w, "read failed", 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
	})

	mux.HandleFunc("/api/shotinfo", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": C.GoString(C.dsh_shot_status())})
	})

	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Bundle string `json:"bundle"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if err := json.Unmarshal(b, &req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		cb := C.CString(req.Bundle)
		defer C.free(unsafe.Pointer(cb))
		rc := C.dsh_open(cb)
		json.NewEncoder(w).Encode(map[string]interface{}{"rc": int(rc)})
	})
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		p--
		b[p] = '-'
	}
	return string(b[p:])
}

func init() {
	tapImpl = func(x, y float64) int {
		return int(C.dsh_tap(C.double(x), C.double(y)))
	}
	swipeImpl = func(x1, y1, x2, y2 float64, ms int) int {
		return int(C.dsh_swipe(C.double(x1), C.double(y1), C.double(x2), C.double(y2), C.int(ms)))
	}
	shotImpl = func(path string) int {
		cp := C.CString(path)
		defer C.free(unsafe.Pointer(cp))
		return int(C.dsh_shot(cp))
	}
	clipSetImpl = func(s string) int {
		cs := C.CString(s)
		defer C.free(unsafe.Pointer(cs))
		return int(C.dsh_clip_set(cs))
	}
	clipGetImpl = func() string { return C.GoString(C.dsh_clip_get()) }
	notifyImpl = func(t, b string) int {
		ct := C.CString(t)
		cb := C.CString(b)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cb))
		return int(C.dsh_notify(ct, cb))
	}
	vibrateImpl = func() int { return int(C.dsh_vibrate()) }
	sayImpl = func(t string) int {
		ct := C.CString(t)
		defer C.free(unsafe.Pointer(ct))
		return int(C.dsh_say(ct))
	}
	listAppsImpl = func() string { return C.GoString(C.dsh_list_apps()) }
	deviceInfoImpl = func() string { return C.GoString(C.dsh_device_info()) }
	openURLImpl = func(u string) int {
		cu := C.CString(u)
		defer C.free(unsafe.Pointer(cu))
		return int(C.dsh_open_url(cu))
	}
}

func init() {
	// 让 agent 知道当前监听端口（install_ipa 构造本地下载链接用）
	if p := os.Getenv("DSH_PORT"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			currentPort = n
		}
	}
}
