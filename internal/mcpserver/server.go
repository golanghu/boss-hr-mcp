// Package mcpserver 注册 9 个 MCP 工具并统一返回人话提示。
package mcpserver

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/golanghu/boss-hr-mcp/internal/browser"
	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
	"github.com/golanghu/boss-hr-mcp/internal/filter"
	"github.com/golanghu/boss-hr-mcp/internal/pipeline"
	"github.com/golanghu/boss-hr-mcp/internal/report"
	"github.com/golanghu/boss-hr-mcp/internal/store"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Service 持有流水线依赖。
type Service struct {
	store    *store.Store
	browser  *browser.Browser
	pipeline *pipeline.Pipeline
}

// New 创建服务。
func New() (*Service, error) {
	st, err := store.Open()
	if err != nil {
		return nil, err
	}
	b := browser.New()
	return &Service{store: st, browser: b, pipeline: pipeline.New(st, b)}, nil
}

func (s *Service) ensureBrowser() domain.Result {
	if err := s.browser.Connect(); err != nil {
		return domain.Err("BROWSER_FAILED", err.Error(), "请确认已安装 Chrome，并允许程序打开浏览器")
	}
	if ok, msg := s.browser.IsLoggedIn(); !ok {
		return domain.Err("NEED_LOGIN", msg, "在浏览器中完成登录后回复“好了”")
	}
	return domain.OK("", nil)
}

func argsOf(req mcp.CallToolRequest) map[string]any {
	switch v := req.Params.Arguments.(type) {
	case map[string]any:
		return v
	}
	return map[string]any{}
}

func strArg(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		switch x := v.(type) {
		case string:
			return strings.TrimSpace(x)
		case float64:
			return strconv.Itoa(int(x))
		}
	}
	return ""
}

func intArg(args map[string]any, key string) int {
	if v, ok := args[key]; ok {
		switch x := v.(type) {
		case float64:
			return int(x)
		case int:
			return x
		case string:
			n, _ := strconv.Atoi(x)
			return n
		}
	}
	return 0
}

func boolArg(args map[string]any, key string) bool {
	if v, ok := args[key]; ok {
		switch x := v.(type) {
		case bool:
			return x
		case string:
			return strings.EqualFold(x, "true") || x == "1" || strings.Contains(x, "确认")
		}
	}
	return false
}

func splitList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	s = strings.NewReplacer("、", ",", "，", ",", ";", ",", "；", ",").Replace(s)
	parts := strings.Split(s, ",")
	out := []string{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func reply(r domain.Result) (*mcp.CallToolResult, error) {
	return mcp.NewToolResultText(r.ToJSON()), nil
}

// Register 注册所有工具。
func (s *Service) Register(srv *server.MCPServer) {
	srv.AddTool(mcp.NewTool("boss_setup",
		mcp.WithDescription("建立或切换岗位模板。HR 说不清参数时，先问岗位名称、城市、薪资、经验，年龄可问可不问。"),
		mcp.WithString("name", mcp.Description("模板名称，例如：AI产品经理")),
		mcp.WithString("job_title", mcp.Description("岗位名称")),
		mcp.WithString("company", mcp.Description("公司名称，可选")),
		mcp.WithString("city", mcp.Description("城市，例如：北京")),
		mcp.WithString("salary", mcp.Description("薪资范围，例如：20-30K")),
		mcp.WithString("experience", mcp.Description("经验要求，例如：3-5年")),
		mcp.WithString("age_range", mcp.Description("年龄范围，例如：27-35；不填表示不过滤年龄")),
		mcp.WithString("keywords", mcp.Description("搜索关键词，多个用逗号分隔")),
		mcp.WithString("must_have", mcp.Description("硬性要求，多个用逗号分隔")),
		mcp.WithString("nice_to_have", mcp.Description("加分项，多个用逗号分隔")),
	), s.handleSetup)

	srv.AddTool(mcp.NewTool("boss_status",
		mcp.WithDescription("查看登录状态、浏览器连接、候选人统计和上次任务进度。"),
	), s.handleStatus)

	srv.AddTool(mcp.NewTool("boss_search",
		mcp.WithDescription("按关键词搜索候选人，城市/经验/薪资/年龄条件生效，自动截图并提取永久链接。执行前先复述条件请 HR 确认。"),
		mcp.WithString("keyword", mcp.Description("搜索关键词，例如：AI产品经理")),
		mcp.WithString("profile_name", mcp.Description("使用已有岗位模板名称，可选")),
		mcp.WithString("city", mcp.Description("城市，覆盖模板")),
		mcp.WithString("experience", mcp.Description("经验，例如：3-5年，覆盖模板")),
		mcp.WithString("salary", mcp.Description("薪资，例如：20-30K，覆盖模板")),
		mcp.WithString("age_range", mcp.Description("年龄范围，例如：27-35；不填不过滤")),
		mcp.WithNumber("count", mcp.Description("期望数量，默认 30")),
	), s.handleSearch)

	srv.AddTool(mcp.NewTool("boss_list",
		mcp.WithDescription("查询本地候选人库，支持按状态、来源关键词筛选。"),
		mcp.WithString("status", mcp.Description("状态：new/viewed/shortlisted/greeted/rejected/filtered_age")),
		mcp.WithString("keyword", mcp.Description("来源关键词")),
		mcp.WithNumber("limit", mcp.Description("最多返回条数，默认 20")),
	), s.handleList)

	srv.AddTool(mcp.NewTool("boss_view",
		mcp.WithDescription("查看某位候选人的简历并提取分享链接。"),
		mcp.WithNumber("index", mcp.Description("搜索结果序号，从 0 开始")),
		mcp.WithString("expect_id", mcp.Description("候选人 ID，可选")),
	), s.handleView)

	srv.AddTool(mcp.NewTool("boss_screen",
		mcp.WithDescription("按岗位模板对候选人做硬过滤与评分，Top N 标记为候选。"),
		mcp.WithNumber("top_n", mcp.Description("返回前 N 名，默认 15")),
		mcp.WithString("profile_name", mcp.Description("岗位模板名称，可选")),
	), s.handleScreen)

	srv.AddTool(mcp.NewTool("boss_report",
		mcp.WithDescription("生成单一 PDF 报告（含封面、岗位说明、Top 表格、跟进表、简历截图）并自动打开。"),
		mcp.WithNumber("top_n", mcp.Description("导出前 N 名，默认 15")),
		mcp.WithString("title", mcp.Description("报告标题，可选")),
	), s.handleReport)

	srv.AddTool(mcp.NewTool("boss_greet",
		mcp.WithDescription("向候选人打招呼。必须先询问 HR 确认，confirm=true 才真正发送。"),
		mcp.WithNumber("index", mcp.Description("候选人序号，从 0 开始")),
		mcp.WithString("expect_id", mcp.Description("候选人 ID，可选")),
		mcp.WithString("message", mcp.Description("招呼语，可选")),
		mcp.WithBoolean("confirm", mcp.Description("HR 明确确认后才传 true")),
	), s.handleGreet)

	srv.AddTool(mcp.NewTool("boss_doctor",
		mcp.WithDescription("自检运行环境与页面选择器，供排查问题。"),
	), s.handleDoctor)
}

func (s *Service) handleSetup(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	name := strArg(a, "name")
	jobTitle := strArg(a, "job_title")
	if name == "" && jobTitle == "" {
		return reply(domain.Err("NEED_CONFIRM",
			"要建立岗位模板，我需要知道岗位名称（例如 AI 产品经理）和模板名称。请直接告诉我。",
			"例如：帮我建一个叫“AI产品经理”的模板，岗位是 AI 产品经理"))
	}
	if name == "" {
		name = jobTitle
	}
	ageMin, ageMax := 0, 0
	if ar := strArg(a, "age_range"); ar != "" {
		parts := strings.FieldsFunc(ar, func(r rune) bool {
			return r == '-' || r == '~' || r == '至' || r == '到' || r == '—'
		})
		if len(parts) >= 1 {
			ageMin, _ = strconv.Atoi(parts[0])
		}
		if len(parts) >= 2 {
			ageMax, _ = strconv.Atoi(parts[1])
		}
	}
	prof := &config.Profile{
		Name: name, JobTitle: jobTitle, Company: strArg(a, "company"),
		City: strArg(a, "city"), Experience: strArg(a, "experience"),
		SalaryMinK: filter.ParseSalaryMinK(strArg(a, "salary")),
		SalaryMaxK: filter.ParseSalaryMaxK(strArg(a, "salary")),
		AgeMin:     ageMin, AgeMax: ageMax,
		Keywords:     splitList(strArg(a, "keywords")),
		MustHave:     splitList(strArg(a, "must_have")),
		NiceToHave:   splitList(strArg(a, "nice_to_have")),
		DomainWords:  splitList(strArg(a, "nice_to_have")),
		TechWords:    splitList(strArg(a, "keywords")),
		BonusWords:   []string{"0-1", "从0到1"},
		ExcludeState: []string{"暂不考虑"},
	}
	if prof.JobTitle != "" && len(prof.Keywords) == 0 {
		prof.Keywords = []string{prof.JobTitle}
	}
	if err := s.pipeline.SaveProfile(prof); err != nil {
		return reply(domain.Err("DB_ERROR", "保存模板失败："+err.Error(), "请稍后重试"))
	}
	return reply(domain.OK(fmt.Sprintf("已保存岗位模板“%s”。以后你只要说“用 %s 模板”即可。", name, name), prof))
}

func (s *Service) handleStatus(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return reply(s.pipeline.Status())
}

func (s *Service) handleSearch(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	ageMin, ageMax := 0, 0
	if ar := strArg(a, "age_range"); ar != "" {
		parts := strings.FieldsFunc(ar, func(r rune) bool {
			return r == '-' || r == '~' || r == '至' || r == '到' || r == '—'
		})
		if len(parts) >= 1 {
			ageMin, _ = strconv.Atoi(parts[0])
		}
		if len(parts) >= 2 {
			ageMax, _ = strconv.Atoi(parts[1])
		}
	}
	if init := s.ensureBrowser(); init.Code != "OK" {
		return reply(init)
	}
	count := intArg(a, "count")
	if count == 0 {
		count = 30
	}
	_, r := s.pipeline.Search(ctx, config.SearchRequest{
		Keyword: strArg(a, "keyword"), ProfileID: strArg(a, "profile_name"),
		City: strArg(a, "city"), Experience: strArg(a, "experience"),
		Salary: strArg(a, "salary"), AgeMin: ageMin, AgeMax: ageMax, Count: count,
	})
	if r.Code != "OK" {
		return reply(r)
	}
	return reply(r)
}

func (s *Service) handleList(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	limit := intArg(a, "limit")
	if limit <= 0 {
		limit = 20
	}
	list, err := s.store.QueryCandidates(store.QueryFilter{
		Status: strArg(a, "status"), Keyword: strArg(a, "keyword"), Limit: limit,
	})
	if err != nil {
		return reply(domain.Err("DB_ERROR", "查询失败："+err.Error(), "请稍后重试"))
	}
	brief := make([]map[string]any, 0, len(list))
	for _, c := range list {
		brief = append(brief, map[string]any{
			"expectId": c.ExpectID, "name": c.Name, "age": c.Age, "score": c.Score,
			"company": c.Company, "status": c.Status, "share_url": c.ShareURL,
		})
	}
	return reply(domain.OK(fmt.Sprintf("找到 %d 位候选人（仅显示摘要）。", len(brief)), brief))
}

func (s *Service) handleView(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	if init := s.ensureBrowser(); init.Code != "OK" {
		return reply(init)
	}
	_, r := s.pipeline.View(ctx, intArg(a, "index"), strArg(a, "expect_id"))
	return reply(r)
}

func (s *Service) handleScreen(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	topN := intArg(a, "top_n")
	if topN <= 0 {
		topN = 15
	}
	list, r := s.pipeline.Screen(topN, strArg(a, "profile_name"))
	if r.Code != "OK" {
		return reply(r)
	}
	brief := make([]map[string]any, 0, len(list))
	for i, c := range list {
		brief = append(brief, map[string]any{
			"rank": i + 1, "expectId": c.ExpectID, "name": c.Name, "score": c.Score,
			"reason": c.ScoreDetail, "share_url": c.ShareURL,
		})
	}
	return reply(domain.OK(r.UserMessage, brief))
}

func (s *Service) handleReport(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	topN := intArg(a, "top_n")
	if topN <= 0 {
		topN = 15
	}
	shortlisted, err := s.store.QueryCandidates(store.QueryFilter{
		Status: domain.StatusShortlisted, Limit: topN,
	})
	if err != nil || len(shortlisted) == 0 {
		return reply(domain.Err("NO_CANDIDATE", "还没有候选名单，请先做筛选评分", "回复“开始筛选”即可"))
	}
	stats, _ := s.store.Stats()
	title := strArg(a, "title")
	if title == "" {
		title = "候选人报告"
	}
	var prof *config.Profile
	if names, _ := s.pipeline.ListProfiles(); len(names) > 0 {
		prof, _ = s.pipeline.GetProfile(names[0])
	}
	conditions := "年龄未指定时不过滤"
	if prof != nil {
		conditions = fmt.Sprintf("城市：%s；薪资：%d-%dK；经验：%s", prof.City, prof.SalaryMinK, prof.SalaryMaxK, prof.Experience)
		if prof.AgeMin > 0 || prof.AgeMax > 0 {
			conditions += fmt.Sprintf("；年龄：%d-%d 岁", prof.AgeMin, prof.AgeMax)
		}
	}
	keywords := []string{}
	for _, c := range shortlisted {
		if c.SourceWord != "" {
			keywords = append(keywords, c.SourceWord)
		}
	}
	d := report.Data{
		Title: title, Subtitle: "BOSS 直聘候选人精筛结果", Date: time.Now().Format("2006-01-02"),
		Company: "招聘助手", JD: jdText(prof), Keywords: strings.Join(unique(keywords), "、"),
		Conditions: conditions, Total: stats["total"], Shortlisted: stats[domain.StatusShortlisted],
		TopN: len(shortlisted), Candidates: shortlisted,
	}
	br, err := s.browser.Rod()
	if err != nil {
		if init := s.ensureBrowser(); init.Code != "OK" {
			return reply(init)
		}
		br, _ = s.browser.Rod()
	}
	path, err := report.Generate(d, br)
	if err != nil {
		return reply(domain.Err("PDF_FAILED", "生成 PDF 失败："+err.Error(), "请稍后重试"))
	}
	_ = report.Open(path)
	return reply(domain.OK("报告已生成并打开："+path+"　（这是一个 PDF 文件，可直接转发）", map[string]any{"path": path}))
}

func jdText(p *config.Profile) string {
	if p == nil {
		return "未提供岗位说明。"
	}
	parts := []string{}
	if p.JobTitle != "" {
		parts = append(parts, "岗位："+p.JobTitle)
	}
	if p.Company != "" {
		parts = append(parts, "公司："+p.Company)
	}
	if len(p.MustHave) > 0 {
		parts = append(parts, "要求："+strings.Join(p.MustHave, "、"))
	}
	if len(p.NiceToHave) > 0 {
		parts = append(parts, "加分项："+strings.Join(p.NiceToHave, "、"))
	}
	if p.SalaryMaxK > 0 {
		parts = append(parts, "薪资："+filter.FormatSalary(p.SalaryMinK, p.SalaryMaxK))
	}
	if p.City != "" {
		parts = append(parts, "工作地："+p.City)
	}
	if len(parts) == 0 {
		return "未提供岗位说明。"
	}
	return strings.Join(parts, "　|　")
}

func unique(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (s *Service) handleGreet(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := argsOf(req)
	if init := s.ensureBrowser(); init.Code != "OK" {
		return reply(init)
	}
	r := s.pipeline.Greet(ctx, intArg(a, "index"), strArg(a, "expect_id"),
		strArg(a, "message"), boolArg(a, "confirm"))
	return reply(r)
}

func (s *Service) handleDoctor(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	stats, _ := s.store.Stats()
	data := map[string]any{
		"go_version": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH,
		"data_dir": config.RootDir(), "selectors": "使用内置选择器，可通过 data/overrides.json 覆盖",
		"candidates": stats, "chrome_profile": config.ChromeProfileDir(),
	}
	_, err := os.Stat(config.DBPath())
	data["db_ok"] = err == nil
	return reply(domain.OK("自检完成。", data))
}

// RunStdio 启动 stdio MCP 服务。
func (s *Service) RunStdio() error {
	srv := server.NewMCPServer("招聘助手", "0.1.0",
		server.WithToolCapabilities(false), server.WithRecovery())
	s.Register(srv)
	defer s.store.Close()
	return server.ServeStdio(srv)
}
