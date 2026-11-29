package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var extraToolDefs2 = []map[string]interface{}{
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "run_shell",
			"description": "在设备上执行 shell 命令并返回输出（需要越狱；沙盒环境下会报 EPERM）。可用于 git、编译、脚本、系统命令。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"cmd":     map[string]interface{}{"type": "string"},
					"timeout": map[string]interface{}{"type": "integer", "description": "秒，默认 30"},
				},
				"required": []string{"cmd"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "grep_files",
			"description": "在目录里按正则搜索文件内容，返回 文件:行号:内容。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"dir":     map[string]interface{}{"type": "string", "description": "搜索目录"},
					"pattern": map[string]interface{}{"type": "string", "description": "正则"},
					"glob":    map[string]interface{}{"type": "string", "description": "可选，如 *.swift"},
				},
				"required": []string{"dir", "pattern"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "find_files",
			"description": "按文件名 glob 查找文件，如 *.py。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"dir":     map[string]interface{}{"type": "string"},
					"pattern": map[string]interface{}{"type": "string", "description": "如 *.py 或 config*"},
				},
				"required": []string{"dir", "pattern"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "make_docx",
			"description": "生成真正的 Word 文档（.docx）。content 用 \\n 分段，以 # 开头视为标题。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path":    map[string]interface{}{"type": "string"},
					"content": map[string]interface{}{"type": "string"},
				},
				"required": []string{"path", "content"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "tap_screen",
			"description": "在屏幕上点击一个坐标（x,y 为手机逻辑坐标）。越狱环境下有效。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"x": map[string]interface{}{"type": "number"},
					"y": map[string]interface{}{"type": "number"},
				},
				"required": []string{"x", "y"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "swipe_screen",
			"description": "在屏幕上滑动（从 x1,y1 到 x2,y2，毫秒时长）。越狱环境下有效。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"x1": map[string]interface{}{"type": "number"},
					"y1": map[string]interface{}{"type": "number"},
					"x2": map[string]interface{}{"type": "number"},
					"y2": map[string]interface{}{"type": "number"},
					"ms": map[string]interface{}{"type": "integer"},
				},
				"required": []string{"x1", "y1", "x2", "y2"},
			},
		},
	},
}

// 由 hid.go（lib 模式）注入
var tapImpl func(float64, float64) int
var swipeImpl func(float64, float64, float64, float64, int) int

func execExtraTool2(name, argsJSON string) (string, bool) {
	var a map[string]interface{}
	json.Unmarshal([]byte(argsJSON), &a)
	str := func(k string) string {
		if v, ok := a[k].(string); ok {
			return v
		}
		return ""
	}
	num := func(k string) float64 {
		if v, ok := a[k].(float64); ok {
			return v
		}
		return 0
	}

	switch name {
	case "run_shell":
		cmd := str("cmd")
		if cmd == "" {
			return "错误：缺少 cmd", true
		}
		to := 30
		if v, ok := a["timeout"].(float64); ok && v > 0 && v <= 300 {
			to = int(v)
		}
		out, code := runShell(cmd, time.Duration(to)*time.Second)
		if len(out) > 20000 {
			out = out[:20000] + "\n...[截断]"
		}
		if code == -1 && strings.Contains(out, "operation not permitted") {
			return "命令被沙盒拒绝（未越狱或 App 未拿到 platform-application）。原始输出：" + out, true
		}
		return fmt.Sprintf("exit=%d\n%s", code, out), true

	case "grep_files":
		dir := str("dir")
		pat := str("pattern")
		if dir == "" || pat == "" {
			return "错误：缺少 dir/pattern", true
		}
		full, ok := safeJoin(homeDir(), dir)
		if !ok {
			return "错误：路径越界", true
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return "正则无效：" + err.Error(), true
		}
		g := str("glob")
		var sb strings.Builder
		hits := 0
		filepath.Walk(full, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || hits >= 200 {
				return nil
			}
			if g != "" {
				if ok, _ := filepath.Match(g, filepath.Base(p)); !ok {
					return nil
				}
			}
			if info.Size() > 2<<20 {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			for i, line := range strings.Split(string(b), "\n") {
				if re.MatchString(line) {
					rel, _ := filepath.Rel(homeDir(), p)
					fmt.Fprintf(&sb, "%s:%d: %s\n", rel, i+1, strings.TrimSpace(truncStr(line, 160)))
					hits++
					if hits >= 200 {
						break
					}
				}
			}
			return nil
		})
		if hits == 0 {
			return "没有匹配。", true
		}
		return sb.String(), true

	case "find_files":
		dir := str("dir")
		pat := str("pattern")
		full, ok := safeJoin(homeDir(), dir)
		if !ok {
			return "错误：路径越界", true
		}
		var sb strings.Builder
		n := 0
		filepath.Walk(full, func(p string, info os.FileInfo, err error) error {
			if err != nil || n >= 300 {
				return nil
			}
			if ok, _ := filepath.Match(pat, filepath.Base(p)); ok {
				rel, _ := filepath.Rel(homeDir(), p)
				sz := int64(0)
				if info != nil {
					sz = info.Size()
				}
				fmt.Fprintf(&sb, "%s (%d)\n", rel, sz)
				n++
			}
			return nil
		})
		if n == 0 {
			return "没有匹配的文件。", true
		}
		return sb.String(), true

	case "make_docx":
		full, ok := safeJoin(homeDir(), str("path"))
		if !ok {
			return "错误：路径越界", true
		}
		content := str("content")
		if content == "" {
			return "错误：content 为空", true
		}
		os.MkdirAll(filepath.Dir(full), 0755)
		if err := writeDocx(full, content); err != nil {
			return "生成失败：" + err.Error(), true
		}
		st, _ := os.Stat(full)
		return fmt.Sprintf("已生成 Word：%s（%d 字节）", str("path"), st.Size()), true

	case "tap_screen":
		if tapImpl == nil {
			return "当前构建没有 HID 注入能力", true
		}
		rc := tapImpl(num("x"), num("y"))
		if rc != 0 {
			return fmt.Sprintf("点击失败 rc=%d（未越狱时沙盒会拦）", rc), true
		}
		return fmt.Sprintf("已点击 (%.0f, %.0f)", num("x"), num("y")), true

	case "swipe_screen":
		if swipeImpl == nil {
			return "当前构建没有 HID 注入能力", true
		}
		ms := 300
		if v, ok := a["ms"].(float64); ok && v > 0 {
			ms = int(v)
		}
		rc := swipeImpl(num("x1"), num("y1"), num("x2"), num("y2"), ms)
		if rc != 0 {
			return fmt.Sprintf("滑动失败 rc=%d", rc), true
		}
		return "已滑动", true
	}
	return "", false
}

func truncStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func writeDocx(path, content string) error {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	add := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, body)
		return err
	}

	if err := add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`); err != nil {
		return err
	}
	if err := add("_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`); err != nil {
		return err
	}

	var ps strings.Builder
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			ps.WriteString("<w:p/>")
			continue
		}
		if strings.HasPrefix(t, "# ") {
			ps.WriteString(`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="36"/></w:rPr><w:t xml:space="preserve">` + escXML(strings.TrimPrefix(t, "# ")) + `</w:t></w:r></w:p>`)
			continue
		}
		if strings.HasPrefix(t, "## ") {
			ps.WriteString(`<w:p><w:r><w:rPr><w:b/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve">` + escXML(strings.TrimPrefix(t, "## ")) + `</w:t></w:r></w:p>`)
			continue
		}
		ps.WriteString(`<w:p><w:r><w:t xml:space="preserve">` + escXML(t) + `</w:t></w:r></w:p>`)
	}

	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:body>` + ps.String() + `
<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>
</w:body></w:document>`
	if err := add("word/document.xml", doc); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

