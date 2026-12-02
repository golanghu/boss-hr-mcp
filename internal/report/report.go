// Package report 生成含封面、岗位说明与详情截图的单一 PDF 报告。
package report

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
)

// Data 报告模板数据。
type Data struct {
	Title       string
	Subtitle    string
	Date        string
	Company     string
	JD          string
	Keywords    string
	Conditions  string
	Total       int
	Shortlisted int
	TopN        int
	Candidates  []*domain.Candidate
}

type viewData struct {
	Data
	Rows    []row
	Details []detail
}

type row struct {
	No, Name, Score, Age, Experience, Education, Company, Salary, Status, School string
	Link                                                                         template.HTML
	Core                                                                         string
}

type detail struct {
	No, Name, Company, Score, Meta string
	Link                           template.HTML
	Desc                           string
	Images                         []template.HTML
}

const tpl = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<style>
@page { size: A4; margin: 0; }
body { font-family: "Microsoft YaHei", "PingFang SC", sans-serif; color:#1f2937; margin:0; font-size:12px; }
.cover { height: 297mm; page-break-after: always; padding: 42mm 24mm 24mm; box-sizing:border-box;
  background:linear-gradient(135deg,#eef4ff 0%,#ffffff 60%); }
.cover .tag { display:inline-block; background:#2563eb; color:#fff; padding:6px 14px; border-radius:20px; font-size:12px; }
.cover h1 { font-size:36px; margin:24px 0 8px; color:#111827; }
.cover h2 { font-size:18px; font-weight:400; color:#4b5563; margin:0 0 42px; }
.cover .box { background:#fff; border:1px solid #e5e7eb; border-radius:10px; padding:22px; margin-bottom:18px; }
.cover .box h3 { margin:0 0 12px; font-size:14px; color:#2563eb; }
.cover .kv { line-height:1.9; color:#374151; }
.cover .foot { margin-top:60px; color:#9ca3af; font-size:11px; }
.section { padding: 14mm 12mm; page-break-before: always; }
.section h2 { font-size:20px; color:#111827; border-left:5px solid #2563eb; padding-left:10px; }
table { width:100%; border-collapse:collapse; font-size:10px; }
th,td { border:1px solid #d1d5db; padding:5px 6px; text-align:left; vertical-align:top; }
th { background:#f3f4f6; }
a { color:#2563eb; }
.card { border:1px solid #e5e7eb; border-radius:8px; padding:12px; margin-bottom:12px; page-break-inside:avoid; }
.card h3 { margin:0 0 6px; font-size:14px; }
.card .meta { color:#6b7280; margin-bottom:8px; }
.card img { max-width:100%; max-height:120mm; display:block; margin:6px 0; border:1px solid #eee; }
.small { color:#6b7280; }
</style></head><body>
<div class="cover">
  <span class="tag">候选人报告 · 由招聘助手生成</span>
  <h1>{{.Title}}</h1>
  <h2>{{.Subtitle}}</h2>
  <div class="box"><h3>岗位说明</h3><div class="kv">{{.JD}}</div></div>
  <div class="box"><h3>本次搜索条件</h3><div class="kv">{{.Conditions}}<br>关键词：{{.Keywords}}</div></div>
  <div class="box"><h3>数据概览</h3><div class="kv">候选人库共 {{.Total}} 人；进入候选名单 {{.Shortlisted}} 人；本报告展示 Top {{.TopN}}。</div></div>
  <div class="foot">生成时间：{{.Date}}　|　来源：BOSS 直聘（本人账号检索）　|　仅供内部招聘使用</div>
</div>
<div class="section">
  <h2>Top {{.TopN}} 候选人</h2>
  <table><thead><tr><th>#</th><th>姓名</th><th>分数</th><th>年龄</th><th>经验</th><th>学历</th><th>公司</th><th>薪资</th><th>状态</th><th>院校</th><th>链接</th><th>核心优势</th></tr></thead>
  <tbody>{{range .Rows}}<tr><td>{{.No}}</td><td><b>{{.Name}}</b></td><td>{{.Score}}</td><td>{{.Age}}</td><td>{{.Experience}}</td><td>{{.Education}}</td><td>{{.Company}}</td><td>{{.Salary}}</td><td>{{.Status}}</td><td>{{.School}}</td><td>{{.Link}}</td><td>{{.Core}}</td></tr>{{end}}</tbody></table>
</div>
<div class="section">
  <h2>跟进状态</h2>
  <table><thead><tr><th>姓名</th><th>分数</th><th>BOSS 链接</th><th>沟通</th><th>简历</th><th>一面</th><th>二面</th><th>备注</th></tr></thead>
  <tbody>{{range .Rows}}<tr><td>{{.Name}}</td><td>{{.Score}}</td><td>{{.Link}}</td><td></td><td></td><td></td><td></td><td></td></tr>{{end}}</tbody></table>
</div>
<div class="section">
  <h2>候选人详情</h2>
  {{range .Details}}<div class="card"><h3>{{.No}}. {{.Name}}（{{.Company}}）· {{.Score}} 分</h3>
  <div class="meta">{{.Meta}}</div>{{.Link}}<div>{{.Desc}}</div>{{range .Images}}{{.}}{{end}}</div>{{end}}
</div>
</body></html>`

func safe(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// RenderHTML 生成报告 HTML，便于复用与测试。
func RenderHTML(d Data) (string, error) {
	vd := viewData{Data: d}
	for i, c := range d.Candidates {
		link := template.HTML("待获取")
		if c.ShareURL != "" {
			link = template.HTML(fmt.Sprintf(`<a href="%s">候选人链接</a>`, template.HTMLEscapeString(c.ShareURL)))
		}
		core := c.FullText
		if len(core) > 120 {
			core = core[:120]
		}
		ageText := safe(c.Age)
		if !c.AgeKnown && strings.TrimSpace(c.Age) == "" {
			ageText = "年龄未知（已保留）"
		}
		vd.Rows = append(vd.Rows, row{
			No: fmt.Sprint(i + 1), Name: safe(c.Name), Score: fmt.Sprint(c.Score),
			Age: ageText, Experience: safe(c.Experience), Education: safe(c.Education),
			Company: safe(c.Company), Salary: safe(c.Salary), Status: safe(c.JobStatus),
			School: safe(c.School), Link: link,
			Core: strings.ReplaceAll(strings.ReplaceAll(core, "\n", " "), "|", "/"),
		})
		meta := strings.Join([]string{safe(c.Age), safe(c.Experience), safe(c.Education),
			safe(c.JobStatus), safe(c.Salary), safe(c.School)}, " | ")
		desc := c.FullText
		if len(desc) > 400 {
			desc = desc[:400]
		}
		if c.ScoreDetail != "" {
			desc += "　　评分依据：" + c.ScoreDetail
		}
		det := detail{
			No: fmt.Sprint(i + 1), Name: safe(c.Name), Company: safe(c.Company),
			Score: fmt.Sprint(c.Score), Meta: meta, Link: link, Desc: desc,
		}
		for _, p := range c.Screenshots {
			b, err := os.ReadFile(p)
			if err != nil || len(b) == 0 {
				continue
			}
			src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			det.Images = append(det.Images, template.HTML(`<img src="`+src+`" alt="简历截图">`))
		}
		if c.ShareCard != "" {
			if b, err := os.ReadFile(c.ShareCard); err == nil && len(b) > 0 {
				src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
				det.Images = append(det.Images, template.HTML(`<img src="`+src+`" alt="转发卡片">`))
			}
		}
		vd.Details = append(vd.Details, det)
	}

	t, err := template.New("report").Parse(tpl)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, vd); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Generate 生成 PDF，返回文件路径。
func Generate(d Data, br *rod.Browser) (string, error) {
	html, err := RenderHTML(d)
	if err != nil {
		return "", err
	}
	htmlPath := filepath.Join(config.ReportDir(), fmt.Sprintf("_render_%d.html", time.Now().UnixNano()))
	if err := os.WriteFile(htmlPath, []byte(html), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(htmlPath)

	page := br.MustPage()
	defer page.Close()
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(htmlPath)}).String()
	if err := page.Navigate(fileURL); err != nil {
		return "", err
	}
	_ = page.WaitLoad()
	time.Sleep(600 * time.Millisecond)

	stream, err := page.PDF(&proto.PagePrintToPDF{
		PrintBackground: true, PaperWidth: fptr(8.27), PaperHeight: fptr(11.69),
		MarginTop: fptr(0.4), MarginBottom: fptr(0.4), MarginLeft: fptr(0.35), MarginRight: fptr(0.35),
	})
	if err != nil {
		return "", err
	}
	pdfBytes, err := io.ReadAll(stream)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("Top%d_%s_%s.pdf", d.TopN, sanitize(d.Title), time.Now().Format("2006-01-02"))
	pdfPath := filepath.Join(config.ReportDir(), name)
	if err := os.WriteFile(pdfPath, pdfBytes, 0o644); err != nil {
		return "", err
	}
	return pdfPath, nil
}

func fptr(v float64) *float64 { return &v }

func sanitize(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, `\`, "_")
	if s == "" {
		s = "候选人"
	}
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// Open 用系统默认程序打开 PDF（Windows）。
func Open(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Start()
}
