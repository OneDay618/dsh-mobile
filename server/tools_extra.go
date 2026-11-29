package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ---------- 内置工具定义（相当于硬编码插件） ----------
var shotImpl func(string) int

var extraToolDefs = []map[string]interface{}{
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "fetch_url",
			"description": "抓取一个网页或接口，返回正文文本（HTML 会被转成纯文本，最多 8000 字）。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"url": map[string]interface{}{"type": "string"},
				},
				"required": []string{"url"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "web_search",
			"description": "用 DuckDuckGo 搜索关键词，返回标题、链接和摘要。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"query": map[string]interface{}{"type": "string"},
				},
				"required": []string{"query"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "unzip",
			"description": "把沙盒里的 zip 解压到指定目录。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{"type": "string", "description": "zip 文件路径"},
					"to":   map[string]interface{}{"type": "string", "description": "目标目录"},
				},
				"required": []string{"path"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "zip_dir",
			"description": "把一个目录压缩成 zip。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"dir":  map[string]interface{}{"type": "string"},
					"to":   map[string]interface{}{"type": "string", "description": "输出 zip 路径"},
				},
				"required": []string{"dir", "to"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "make_pptx",
			"description": "生成一个真正的 PowerPoint 文件（.pptx）。slides 是数组，每项含 title 和 bullets（字符串数组）。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{"type": "string", "description": "输出路径，如 /Documents/a.pptx"},
					"slides": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"title":   map[string]interface{}{"type": "string"},
								"bullets": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
							},
						},
					},
				},
				"required": []string{"path", "slides"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "screenshot",
			"description": "截取当前屏幕并保存到沙盒（越狱环境下有效）。",
			"parameters": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{"type": "string", "description": "默认 /Documents/shot.png"},
				},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]interface{}{
			"name":        "now",
			"description": "返回设备当前时间。",
			"parameters":  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
	},
}

// ---------- 实现 ----------
func execExtraTool(name, argsJSON string) (string, bool) {
	var a map[string]interface{}
	json.Unmarshal([]byte(argsJSON), &a)
	str := func(k string) string {
		if v, ok := a[k].(string); ok {
			return v
		}
		return ""
	}

	switch name {
	case "now":
		return time.Now().Format("2006-01-02 15:04:05 MST"), true

	case "fetch_url":
		u := str("url")
		if u == "" {
			return "错误：缺少 url", true
		}
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.0 Mobile/15E148 Safari/604.1")
		cli := &http.Client{Timeout: 60 * time.Second}
		resp, err := cli.Do(req)
		if err != nil {
			return "抓取失败：" + err.Error(), true
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
		txt := string(body)
		if strings.Contains(resp.Header.Get("Content-Type"), "html") || strings.Contains(txt, "<html") {
			txt = htmlToText(txt)
		}
		if len(txt) > 8000 {
			txt = txt[:8000] + "\n...[截断]"
		}
		return fmt.Sprintf("HTTP %d，正文：\n%s", resp.StatusCode, txt), true

	case "web_search":
		q := str("query")
		if q == "" {
			return "错误：缺少 query", true
		}
		return ddgSearch(q), true

	case "unzip":
		full, ok := safeJoin(homeDir(), str("path"))
		if !ok {
			return "错误：路径越界", true
		}
		to := str("to")
		if to == "" {
			to = filepath.Dir(str("path")) + "/" + strings.TrimSuffix(filepath.Base(str("path")), ".zip")
		}
		dst, ok2 := safeJoin(homeDir(), to)
		if !ok2 {
			return "错误：目标越界", true
		}
		n, err := unzipTo(full, dst)
		if err != nil {
			return "解压失败：" + err.Error(), true
		}
		return fmt.Sprintf("已解压 %d 个文件到 %s", n, to), true

	case "zip_dir":
		full, ok := safeJoin(homeDir(), str("dir"))
		if !ok {
			return "错误：路径越界", true
		}
		to := str("to")
		if to == "" {
			to = str("dir") + ".zip"
		}
		dst, ok2 := safeJoin(homeDir(), to)
		if !ok2 {
			return "错误：目标越界", true
		}
		n, err := zipDir(full, dst)
		if err != nil {
			return "压缩失败：" + err.Error(), true
		}
		return fmt.Sprintf("已压缩 %d 个文件到 %s", n, to), true

	case "make_pptx":
		full, ok := safeJoin(homeDir(), str("path"))
		if !ok {
			return "错误：路径越界", true
		}
		slides := []pptxSlide{}
		if arr, ok := a["slides"].([]interface{}); ok {
			for _, it := range arr {
				m, _ := it.(map[string]interface{})
				s := pptxSlide{}
				if t, ok := m["title"].(string); ok {
					s.Title = t
				}
				if bs, ok := m["bullets"].([]interface{}); ok {
					for _, b := range bs {
						if t, ok := b.(string); ok {
							s.Bullets = append(s.Bullets, t)
						}
					}
				}
				slides = append(slides, s)
			}
		}
		if len(slides) == 0 {
			return "错误：slides 为空", true
		}
		os.MkdirAll(filepath.Dir(full), 0755)
		if err := writePptx(full, slides); err != nil {
			return "生成失败：" + err.Error(), true
		}
		st, _ := os.Stat(full)
		return fmt.Sprintf("已生成 PPT：%s（%d 页，%d 字节）", str("path"), len(slides), st.Size()), true

	case "screenshot":
		path := str("path")
		if path == "" {
			path = "/Documents/shot.png"
		}
		full, ok := safeJoin(homeDir(), path)
		if !ok {
			return "错误：路径越界", true
		}
		os.MkdirAll(filepath.Dir(full), 0755)
		if shotImpl == nil {
			return "当前构建没有截图能力", true
		}
		rc := shotImpl(full)
		if rc != 0 {
			return fmt.Sprintf("截图失败 rc=%d（未越狱时沙盒会拦）", rc), true
		}
		st, _ := os.Stat(full)
		return fmt.Sprintf("已截图：%s（%d 字节）", path, st.Size()), true
	}
	return "", false
}

// ---------- 辅助实现 ----------
var tagRe = regexp.MustCompile(`(?is)<script.*?</script>|<style.*?</style>|<[^>]+>`)
var spaceRe = regexp.MustCompile(`\s+`)

func htmlToText(h string) string {
	h = tagRe.ReplaceAllString(h, " ")
	h = strings.ReplaceAll(h, "&nbsp;", " ")
	h = strings.ReplaceAll(h, "&amp;", "&")
	h = strings.ReplaceAll(h, "&lt;", "<")
	h = strings.ReplaceAll(h, "&gt;", ">")
	h = strings.ReplaceAll(h, "&quot;", `"`)
	return strings.TrimSpace(spaceRe.ReplaceAllString(h, " "))
}

func ddgSearch(q string) string {
	form := url.Values{}
	form.Set("q", q)
	req, _ := http.NewRequest("POST", "https://html.duckduckgo.com/html/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_1 like Mac OS X) AppleWebKit/605.1.15")

	cli := &http.Client{Timeout: 45 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return "搜索失败：" + err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	h := string(body)

	re := regexp.MustCompile(`(?is)<a[^>]+class="result__a"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	ms := re.FindAllStringSubmatch(h, 8)
	if len(ms) == 0 {
		return "没有找到结果。"
	}
	var sb strings.Builder
	for i, m := range ms {
		title := htmlToText(m[2])
		link := m[1]
		if strings.Contains(link, "uddg=") {
			if u, err := url.Parse(link); err == nil {
				if real := u.Query().Get("uddg"); real != "" {
					link = real
				}
			}
		}
		sb.WriteString(fmt.Sprintf("%d. %s\n   %s\n", i+1, title, link))
	}
	return sb.String()
}

func unzipTo(src, dst string) (int, error) {
	r, err := zip.OpenReader(src)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	n := 0
	for _, f := range r.File {
		p := filepath.Join(dst, f.Name)
		if !strings.HasPrefix(p, filepath.Clean(dst)+string(os.PathSeparator)) && p != dst {
			continue
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(p, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0755)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		w, err := os.Create(p)
		if err != nil {
			rc.Close()
			continue
		}
		io.Copy(w, rc)
		w.Close()
		rc.Close()
		n++
	}
	return n, nil
}

func zipDir(src, dst string) (int, error) {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	n := 0
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return nil
		}
		w, err := zw.Create(rel)
		if err != nil {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		io.Copy(w, f)
		f.Close()
		n++
		return nil
	})
	zw.Close()
	if err != nil {
		return 0, err
	}
	return n, os.WriteFile(dst, buf.Bytes(), 0644)
}

// ---------- pptx ----------
type pptxSlide struct {
	Title   string
	Bullets []string
}

func escXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

func writePptx(path string, slides []pptxSlide) error {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	add := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, content)
		return err
	}

	n := len(slides)
	var overrides strings.Builder
	for i := 1; i <= n; i++ {
		overrides.WriteString(fmt.Sprintf(`<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, i))
	}
	ct := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>
` + overrides.String() + `
</Types>`
	if err := add("[Content_Types].xml", ct); err != nil {
		return err
	}

	if err := add("_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/>
</Relationships>`); err != nil {
		return err
	}

	var sldIds strings.Builder
	var rels strings.Builder
	for i := 1; i <= n; i++ {
		sldIds.WriteString(fmt.Sprintf(`<p:sldId id="%d" r:id="rId%d"/>`, 255+i, i))
		rels.WriteString(fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, i, i))
	}
	pres := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
<p:sldIdLst>` + sldIds.String() + `</p:sldIdLst>
<p:sldSz cx="9144000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/>
</p:presentation>`
	if err := add("ppt/presentation.xml", pres); err != nil {
		return err
	}
	if err := add("ppt/_rels/presentation.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+rels.String()+`</Relationships>`); err != nil {
		return err
	}

	for i, s := range slides {
		var paras strings.Builder
		// 标题
		paras.WriteString(`<a:p><a:r><a:rPr lang="zh-CN" sz="3200" b="1"/><a:t>` + escXML(s.Title) + `</a:t></a:r></a:p>`)
		for _, b := range s.Bullets {
			paras.WriteString(`<a:p><a:pPr lvl="0"/><a:r><a:rPr lang="zh-CN" sz="1800"/><a:t>` + escXML("• "+b) + `</a:t></a:r></a:p>`)
		}
		sl := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
<p:cSld><p:spTree>
<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>
<p:sp><p:nvSpPr><p:cNvPr id="2" name="Content"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
<p:spPr><a:xfrm><a:off x="457200" y="457200"/><a:ext cx="8229600" cy="5943600"/></a:xfrm>
<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>
<p:txBody><a:bodyPr/><a:lstStyle/>` + paras.String() + `</p:txBody></p:sp>
</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`
		if err := add(fmt.Sprintf("ppt/slides/slide%d.xml", i+1), sl); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}
