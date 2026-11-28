//go:build lib

package main

/*
#include <stdlib.h>
const char *dsh_hid_status(void);
int dsh_tap(double px, double py);
int dsh_swipe(double x1, double y1, double x2, double y2, int ms);
int dsh_open(const char *bundleID);
*/
import "C"

import (
	"encoding/json"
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
