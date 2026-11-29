package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var extraToolDefs3 = []map[string]interface{}{
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "clipboard_write",
			"description": "把文字写进系统剪贴板（可直接粘到别的 App）。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{"text": map[string]interface{}{"type": "string"}},
				"required": []string{"text"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "clipboard_read",
			"description": "读取系统剪贴板当前内容。",
			"parameters":  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "notify",
			"description": "发一条本地通知（长任务完成时提醒用户）。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"title": map[string]interface{}{"type": "string"},
					"body":  map[string]interface{}{"type": "string"},
				},
				"required": []string{"title"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "vibrate",
			"description": "让设备震动一下。",
			"parameters":  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "say",
			"description": "用系统语音朗读一段文字。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{"text": map[string]interface{}{"type": "string"}},
				"required": []string{"text"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "list_apps",
			"description": "列出设备上已安装的 App（bundleId 和名称），用来查要打开的包名。",
			"parameters":  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "device_info",
			"description": "读取设备型号、系统版本、屏幕尺寸等信息。",
			"parameters":  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "http_post",
			"description": "发一个 HTTP POST 请求（JSON），返回状态码和响应正文。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"url":  map[string]interface{}{"type": "string"},
					"body": map[string]interface{}{"type": "string", "description": "JSON 字符串"},
				},
				"required": []string{"url"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "hash_text",
			"description": "计算文本的 md5 或 sha256。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text": map[string]interface{}{"type": "string"},
					"alg":  map[string]interface{}{"type": "string", "description": "md5 或 sha256，默认 sha256"},
				},
				"required": []string{"text"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "base64_codec",
			"description": "base64 编码或解码文本。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text": map[string]interface{}{"type": "string"},
					"mode": map[string]interface{}{"type": "string", "description": "encode 或 decode"},
				},
				"required": []string{"text"},
			},
		},
	},
}

var clipSetImpl func(string) int
var clipGetImpl func() string
var notifyImpl func(string, string) int
var vibrateImpl func() int
var sayImpl func(string) int
var listAppsImpl func() string
var deviceInfoImpl func() string

func execExtraTool3(name, argsJSON string) (string, bool) {
	var a map[string]interface{}
	json.Unmarshal([]byte(argsJSON), &a)
	str := func(k string) string {
		if v, ok := a[k].(string); ok {
			return v
		}
		return ""
	}

	switch name {
	case "clipboard_write":
		if clipSetImpl == nil {
			return "当前构建不支持", true
		}
		if rc := clipSetImpl(str("text")); rc != 0 {
			return fmt.Sprintf("写入剪贴板失败 rc=%d", rc), true
		}
		return "已写入剪贴板", true

	case "clipboard_read":
		if clipGetImpl == nil {
			return "当前构建不支持", true
		}
		v := clipGetImpl()
		if v == "" {
			return "（剪贴板为空）", true
		}
		return v, true

	case "notify":
		if notifyImpl == nil {
			return "当前构建不支持", true
		}
		rc := notifyImpl(str("title"), str("body"))
		switch rc {
		case 0:
			return "通知已发出", true
		case -2:
			return "用户没给通知权限（去 设置→通知→DSH 打开）", true
		default:
			return fmt.Sprintf("发送失败 rc=%d", rc), true
		}

	case "vibrate":
		if vibrateImpl == nil {
			return "当前构建不支持", true
		}
		vibrateImpl()
		return "已震动", true

	case "say":
		if sayImpl == nil {
			return "当前构建不支持", true
		}
		sayImpl(str("text"))
		return "正在朗读", true

	case "list_apps":
		if listAppsImpl == nil {
			return "当前构建不支持", true
		}
		out := listAppsImpl()
		if out == "" {
			return "没有拿到 App 列表（可能需要越狱）", true
		}
		return out, true

	case "device_info":
		if deviceInfoImpl == nil {
			return "当前构建不支持", true
		}
		return deviceInfoImpl(), true

	case "http_post":
		u := str("url")
		body := str("body")
		if body == "" {
			body = "{}"
		}
		req, err := http.NewRequest("POST", u, bytes.NewReader([]byte(body)))
		if err != nil {
			return "错误：" + err.Error(), true
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "DSH-Mobile")
		cli := &http.Client{Timeout: 60 * time.Second}
		resp, err := cli.Do(req)
		if err != nil {
			return "请求失败：" + err.Error(), true
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		out := string(b)
		if len(out) > 8000 {
			out = out[:8000] + "...[截断]"
		}
		return fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, out), true

	case "hash_text":
		t := str("text")
		alg := strings.ToLower(str("alg"))
		if alg == "md5" {
			sum := md5.Sum([]byte(t))
			return hex.EncodeToString(sum[:]), true
		}
		sum := sha256.Sum256([]byte(t))
		return hex.EncodeToString(sum[:]), true

	case "base64_codec":
		t := str("text")
		if strings.ToLower(str("mode")) == "decode" {
			b, err := base64.StdEncoding.DecodeString(t)
			if err != nil {
				return "解码失败：" + err.Error(), true
			}
			return string(b), true
		}
		return base64.StdEncoding.EncodeToString([]byte(t)), true
	}
	return "", false
}
