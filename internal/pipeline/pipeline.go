package pipeline

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/golanghu/boss-hr-mcp/internal/browser"
	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
	"github.com/golanghu/boss-hr-mcp/internal/filter"
	"github.com/golanghu/boss-hr-mcp/internal/source"
	"github.com/golanghu/boss-hr-mcp/internal/store"
)

// Pipeline 串联搜索、过滤、查看、评分与持久化。
type Pipeline struct {
	Store   *store.Store
	Browser *browser.Browser
	Source  *source.Boss
}

// New 创建流水线。
func New(st *store.Store, b *browser.Browser) *Pipeline {
	return &Pipeline{Store: st, Browser: b, Source: source.New(b)}
}

// SaveProfile 保存岗位模板。
func (p *Pipeline) SaveProfile(profile *config.Profile) error {
	return p.Store.SaveProfile(profile)
}

// GetProfile 读取岗位模板。
func (p *Pipeline) GetProfile(name string) (*config.Profile, error) {
	return p.Store.GetProfile(name)
}

// ListProfiles 列出模板名称。
func (p *Pipeline) ListProfiles() ([]string, error) { return p.Store.ListProfiles() }

// EffectiveProfile 合并模板与单次对话覆盖项。
func (p *Pipeline) EffectiveProfile(req config.SearchRequest) (*config.Profile, error) {
	var prof *config.Profile
	if req.ProfileID != "" {
		v, err := p.Store.GetProfile(req.ProfileID)
		if err != nil {
			return nil, err
		}
		prof = v
	}
	if prof == nil {
		prof = &config.Profile{
			Name: "临时任务", DomainWords: []string{}, TechWords: []string{},
			BonusWords: []string{}, ExcludeState: []string{"暂不考虑"},
		}
	}
	if req.City != "" {
		prof.City = req.City
	}
	if req.Experience != "" {
		prof.Experience = req.Experience
	}
	if req.Salary != "" {
		prof.SalaryMinK = filter.ParseSalaryMinK(req.Salary)
		prof.SalaryMaxK = filter.ParseSalaryMaxK(req.Salary)
	}
	if req.AgeMin > 0 {
		prof.AgeMin = req.AgeMin
	}
	if req.AgeMax > 0 {
		prof.AgeMax = req.AgeMax
	}
	if req.Keyword != "" && len(prof.Keywords) == 0 {
		prof.Keywords = []string{req.Keyword}
	}
	return prof, nil
}

// Search 执行搜索：四条件过滤 + 截图 + 链接 + 入库。
func (p *Pipeline) Search(ctx context.Context, req config.SearchRequest) (domain.SearchStats, domain.Result) {
	stats := domain.SearchStats{}
	prof, err := p.EffectiveProfile(req)
	if err != nil {
		return stats, domain.Err("NOT_FOUND", "没有找到这个岗位模板", "先说一句“用 XX 模板”，或用 boss_setup 建立模板")
	}
	keywords := prof.Keywords
	if req.Keyword != "" {
		keywords = []string{req.Keyword}
	}
	if len(keywords) == 0 {
		return stats, domain.Err("NEED_CONFIRM", "还没有搜索关键词，请告诉我岗位名称或关键词", "例如：帮我找北京的 AI 产品经理")
	}

	task := &domain.Task{
		ID: fmt.Sprintf("t_%d", time.Now().UnixNano()), Status: "running",
		Keywords: strings.Join(keywords, "、"), TotalKeywords: len(keywords), Stage: "search",
	}
	_ = p.Store.SaveTask(task)

	salary := filter.FormatSalary(prof.SalaryMinK, prof.SalaryMaxK)
	exp := filter.NormalizeExperience(prof.Experience)

	for i, kw := range keywords {
		raw, err := p.Source.Search(ctx, config.SearchRequest{
			Keyword: kw, City: prof.City, Experience: exp, Salary: salary, Count: req.Count,
		})
		if err != nil {
			if shot, ok := p.Browser.CheckVerification(); ok {
				task.Message = "遇到安全验证，已保留已完成数据"
				task.DoneKeywords = i
				_ = p.Store.SaveTask(task)
				return stats, domain.Err("CAPTCHA", "页面弹出了安全验证，请手动完成后回复“继续”", "验证截图："+shot)
			}
			task.Message = err.Error()
			_ = p.Store.SaveTask(task)
			return stats, domain.Err("SEARCH_FAILED", "搜索“"+kw+"”失败："+err.Error(), "可以回复“继续”重试，或检查登录状态")
		}
		stats.Fetched += len(raw)

		for _, c := range raw {
			if c.ExpectID == "" {
				continue
			}
			if p.Store.HasCandidate(c.ExpectID) {
				stats.Duplicates++
				continue
			}
			if filter.ApplyAgeFilter(&c, prof.AgeMin, prof.AgeMax) {
				stats.AgeFiltered++
				c.Status = domain.StatusFilteredAge
				_, _ = p.Store.AddCandidate(&c, kw)
				_, _ = p.Store.UpdateCandidate(c.ExpectID, map[string]any{"status": domain.StatusFilteredAge})
				continue
			}
			if !c.AgeKnown && (prof.AgeMin > 0 || prof.AgeMax > 0) {
				stats.AgeUnknown++
			}

			vr, verr := p.Source.ViewByIndex(ctx, c.Index)
			if verr == nil {
				c.ShareURL = vr.ShareURL
				c.ShareCard = vr.ShareCard
				c.Screenshots = vr.Screenshots
				c.Status = domain.StatusViewed
			}
			added, err := p.Store.AddCandidate(&c, kw)
			if err != nil {
				continue
			}
			if added {
				stats.New++
				if c.Status == domain.StatusViewed {
					_, _ = p.Store.UpdateCandidate(c.ExpectID, map[string]any{
						"share_url": c.ShareURL, "screenshots": c.Screenshots,
						"share_card": c.ShareCard, "status": domain.StatusViewed,
					})
				}
			}
		}
		task.DoneKeywords = i + 1
		_ = p.Store.SaveTask(task)
	}

	m, _ := p.Store.Stats()
	stats.Cumulative = m["total"]
	task.Status = "done"
	task.Stage = "ready_to_screen"
	task.Message = fmt.Sprintf("抓取 %d 人，新增 %d 人，年龄过滤 %d 人", stats.Fetched, stats.New, stats.AgeFiltered)
	_ = p.Store.SaveTask(task)

	msg := fmt.Sprintf("已完成 %d 个关键词，抓取 %d 人，新增 %d 人，年龄过滤 %d 人（年龄未知 %d 人已保留并标注），简历截图和链接已保存。",
		len(keywords), stats.Fetched, stats.New, stats.AgeFiltered, stats.AgeUnknown)
	return stats, domain.OK(msg, stats)
}

// View 按索引或 expectId 查看简历。
func (p *Pipeline) View(ctx context.Context, index int, expectID string) (domain.ViewResult, domain.Result) {
	var vr domain.ViewResult
	var err error
	if expectID != "" {
		vr, err = p.Source.ViewByExpectID(ctx, expectID)
	} else if index >= 0 {
		vr, err = p.Source.ViewByIndex(ctx, index)
	} else {
		return vr, domain.Err("NEED_CONFIRM", "请告诉我候选人的序号或 ID", "先搜索一次，再对 AI 说“查看第 3 位”")
	}
	if err != nil {
		if shot, ok := p.Browser.CheckVerification(); ok {
			return vr, domain.Err("CAPTCHA", "页面弹出安全验证，请手动完成后回复“继续”", "截图："+shot)
		}
		return vr, domain.Err("VIEW_FAILED", err.Error(), "可以回复“继续”重试")
	}
	if vr.ExpectID != "" {
		fields := map[string]any{"status": domain.StatusViewed}
		if vr.ShareURL != "" {
			fields["share_url"] = vr.ShareURL
		}
		if len(vr.Screenshots) > 0 {
			fields["screenshots"] = vr.Screenshots
		}
		if vr.ShareCard != "" {
			fields["share_card"] = vr.ShareCard
		}
		_, _ = p.Store.UpdateCandidate(vr.ExpectID, fields)
	}
	msg := fmt.Sprintf("已查看%s的简历，保存 %d 页截图。", vr.Name, vr.Pages)
	if vr.ShareURL != "" {
		msg += "分享链接已保存。"
	} else {
		msg += "分享链接未解出，已保存转发卡片图片。"
	}
	return vr, domain.OK(msg, vr)
}

// Screen 规则评分并标记 Top N 为 shortlisted。
func (p *Pipeline) Screen(topN int, profileName string) ([]*domain.Candidate, domain.Result) {
	prof, err := p.GetProfile(profileName)
	if err != nil || prof == nil {
		prof = &config.Profile{ExcludeState: []string{"暂不考虑"}}
	}
	list, err := p.Store.QueryCandidates(store.QueryFilter{
		Status: domain.StatusViewed, Limit: 10000,
	})
	if err != nil {
		return nil, domain.Err("DB_ERROR", "读取候选人失败："+err.Error(), "请稍后重试")
	}
	if len(list) == 0 {
		list, _ = p.Store.QueryCandidates(store.QueryFilter{Limit: 10000})
	}
	for _, c := range list {
		r := filter.ScoreCandidate(c, prof)
		c.Score = r.Score
		c.ScoreDetail = r.Detail
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Score > list[j].Score })
	if topN <= 0 || topN > len(list) {
		topN = len(list)
	}
	for i := 0; i < topN; i++ {
		c := list[i]
		if c.Status != domain.StatusShortlisted {
			_, _ = p.Store.UpdateCandidate(c.ExpectID, map[string]any{
				"status": domain.StatusShortlisted, "score": c.Score, "score_detail": c.ScoreDetail,
			})
			c.Status = domain.StatusShortlisted
		}
	}
	return list[:topN], domain.OK(fmt.Sprintf("已完成评分，Top %d 进入候选名单。", topN), map[string]any{"top_n": topN})
}

// Greet 打招呼，需显式确认。
func (p *Pipeline) Greet(ctx context.Context, index int, expectID, message string, confirm bool) domain.Result {
	if !confirm {
		target := expectID
		if target == "" {
			target = fmt.Sprintf("第 %d 位候选人", index)
		}
		return domain.Err("NEED_CONFIRM", "即将向 "+target+" 发送招呼，请确认后再执行", "请回复“确认”")
	}
	ids, err := p.Source.GreetByIndex(ctx, index, message)
	if err != nil {
		return domain.Err("GREET_FAILED", err.Error(), "请检查登录状态后重试")
	}
	eid, _ := ids["ids"].(map[string]string)
	if id, ok := eid["expectId"]; ok && id != "" {
		_, _ = p.Store.UpdateCandidate(id, map[string]any{"status": domain.StatusGreeted})
	}
	_ = p.Store.Audit("greet", fmt.Sprint(ids["ids"]), message)
	return domain.OK("招呼已发送，候选人已进入沟通列表。", ids)
}

// Status 汇报流水线进度。
func (p *Pipeline) Status() domain.Result {
	stats, _ := p.Store.Stats()
	task, _ := p.Store.LatestTask()
	return domain.OK("当前状态如下。", map[string]any{"candidates": stats, "last_task": task})
}
