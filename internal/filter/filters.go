// Package pipeline 编排搜索、过滤、评分与报告流程。
package filter

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
)

var (
	reNum   = regexp.MustCompile(`\d+`)
	reYear  = regexp.MustCompile(`(\d+)\s*[-~至到]\s*(\d+)`)
	reRange = regexp.MustCompile(`(\d+)\s*[kK千]?\s*[-~至到]\s*(\d+)\s*[kK千]?`)
)

// ParseAge 从卡片文本解析年龄；无法识别时返回 (0,false)。
func ParseAge(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	m := reNum.FindString(s)
	if m == "" {
		return 0, false
	}
	n, err := strconv.Atoi(m)
	if err != nil || n < 16 || n > 80 {
		return 0, false
	}
	return n, true
}

// ParseSalaryMaxK 解析薪资上限（单位 K）；面议或无法识别返回 0。
func ParseSalaryMaxK(s string) int {
	if strings.Contains(s, "面议") || strings.TrimSpace(s) == "" {
		return 0
	}
	nums := reNum.FindAllString(s, -1)
	max := 0
	for _, n := range nums {
		v, err := strconv.Atoi(n)
		if err == nil && v > max && v < 1000 {
			max = v
		}
	}
	return max
}

// ParseSalaryMinK 解析薪资下限（单位 K）。
func ParseSalaryMinK(s string) int {
	if strings.Contains(s, "面议") || strings.TrimSpace(s) == "" {
		return 0
	}
	if m := reRange.FindStringSubmatch(s); len(m) == 3 {
		v, _ := strconv.Atoi(m[1])
		return v
	}
	nums := reNum.FindAllString(s, -1)
	if len(nums) > 0 {
		v, _ := strconv.Atoi(nums[0])
		return v
	}
	return 0
}

// NormalizeExperience 把 HR 口语归一化为 BOSS 常见经验档位。
func NormalizeExperience(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "应届") || strings.Contains(s, "在校") {
		return "在校/应届"
	}
	if strings.Contains(s, "不限") {
		return "经验不限"
	}
	if m := reYear.FindStringSubmatch(s); len(m) == 3 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return fmt.Sprintf("%d-%d年", a, b)
	}
	cn := map[string]int{"一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10}
	for k, v := range cn {
		if strings.Contains(s, k+"年") {
			if strings.Contains(s, "以上") {
				return fmt.Sprintf("%d-10年", v)
			}
			return fmt.Sprintf("%d-%d年", v, v+2)
		}
	}
	return s
}

// FormatSalary 根据模板的上下限生成搜索用薪资串。
func FormatSalary(minK, maxK int) string {
	if minK <= 0 && maxK <= 0 {
		return ""
	}
	if minK > 0 && maxK > 0 {
		return fmt.Sprintf("%d-%dK", minK, maxK)
	}
	if maxK > 0 {
		return fmt.Sprintf("%dK以下", maxK)
	}
	return fmt.Sprintf("%dK以上", minK)
}

// cityCodes 常用城市到 BOSS 城市码的映射（参考仓库清单）。
var cityCodes = map[string]string{
	"北京": "101010100", "上海": "101020100", "广州": "101280100",
	"深圳": "101280600", "杭州": "101210100", "成都": "101270100",
	"南京": "101190100", "武汉": "101200100", "西安": "101110100",
	"苏州": "101190400", "天津": "101030100", "重庆": "101040100",
	"长沙": "101250100", "郑州": "101180100", "东莞": "101281600",
	"青岛": "101120200", "合肥": "101220100", "佛山": "101280800",
	"宁波": "101210400", "厦门": "101230200", "大连": "101070200",
	"福州": "101230100", "济南": "101120100", "珠海": "101280700",
	"无锡": "101190200", "昆明": "101290100", "哈尔滨": "101050100",
	"沈阳": "101070100", "长春": "101060100", "石家庄": "101090100",
	"太原": "101100100", "南宁": "101300100", "贵阳": "101260100",
	"兰州": "101160100", "海口": "101310100",
}

// CityCode 返回城市码；空城市返回空串。
func CityCode(city string) string {
	city = strings.TrimSpace(city)
	if city == "" {
		return ""
	}
	if code, ok := cityCodes[city]; ok {
		return code
	}
	return ""
}

// ApplyAgeFilter 按 HR 给定的年龄范围过滤；未给范围时不过滤；年龄未知保留并标注。
// 返回 true 表示应剔除（状态 filtered_age）。
func ApplyAgeFilter(c *domain.Candidate, minAge, maxAge int) bool {
	c.AgeNum, c.AgeKnown = ParseAge(c.Age)
	if minAge <= 0 && maxAge <= 0 {
		return false
	}
	if !c.AgeKnown {
		return false
	}
	if minAge > 0 && c.AgeNum < minAge {
		return true
	}
	if maxAge > 0 && c.AgeNum > maxAge {
		return true
	}
	return false
}

// ScoreResult 评分明细。
type ScoreResult struct {
	Score  int
	Detail string
}

// ScoreCandidate 规则评分；不调用 LLM，保证可复现与可解释。
func ScoreCandidate(c *domain.Candidate, p *config.Profile) ScoreResult {
	cfg := config.ScoringNow()
	score := cfg.Base
	var notes []string
	text := strings.ToLower(c.FullText + " " + strings.Join(c.Skills, " "))

	domainHits := hitWords(text, p.DomainWords)
	add := min(cfg.DomainPerHit*len(domainHits), cfg.DomainMax)
	score += add
	if add > 0 {
		notes = append(notes, fmt.Sprintf("领域词命中 %d 项 +%d", len(domainHits), add))
	}

	techHits := hitWords(text, p.TechWords)
	add = min(cfg.TechPerHit*len(techHits), cfg.TechMax)
	score += add
	if add > 0 {
		notes = append(notes, fmt.Sprintf("技术词命中 %d 项 +%d", len(techHits), add))
	}

	if len(hitWords(text, p.BonusWords)) > 0 {
		score += cfg.Bonus
		notes = append(notes, fmt.Sprintf("加分词 +%d", cfg.Bonus))
	}

	if strings.Contains(c.Education, "博士") {
		score += cfg.Doctor
		notes = append(notes, "博士 +"+itoa(cfg.Doctor))
	} else if strings.Contains(c.Education, "硕士") {
		score += cfg.Master
		notes = append(notes, "硕士 +"+itoa(cfg.Master))
	}

	if c.SalaryMaxK <= 0 {
		c.SalaryMaxK = ParseSalaryMaxK(c.Salary)
	}
	switch {
	case c.SalaryMaxK > 0 && c.SalaryMaxK <= 25:
		score += cfg.SalaryLow
		notes = append(notes, "薪资≤25K +"+itoa(cfg.SalaryLow))
	case c.SalaryMaxK > 25 && c.SalaryMaxK <= 30:
		score += cfg.SalaryMid
		notes = append(notes, "薪资26-30K +"+itoa(cfg.SalaryMid))
	case c.SalaryMaxK > 35:
		score += cfg.SalaryHighPenal
		notes = append(notes, "薪资>35K "+itoa(cfg.SalaryHighPenal))
	}

	if yrs := ParseYears(c.Experience); yrs > 0 {
		switch {
		case yrs >= 3 && yrs <= 7:
			score += cfg.ExpSweet
			notes = append(notes, "经验3-7年 +"+itoa(cfg.ExpSweet))
		case yrs < 2:
			score += cfg.ExpJuniorPenal
			notes = append(notes, "经验<2年 "+itoa(cfg.ExpJuniorPenal))
		}
	}

	if strings.Contains(c.JobStatus, "离职") {
		score += cfg.LeaveReady
		notes = append(notes, "离职状态 +"+itoa(cfg.LeaveReady))
	} else if strings.Contains(c.JobStatus, "月内") {
		score += cfg.MonthReady
		notes = append(notes, "月内到岗 +"+itoa(cfg.MonthReady))
	}

	for _, ex := range p.ExcludeState {
		if ex != "" && strings.Contains(c.JobStatus, ex) {
			notes = append(notes, "命中排除状态："+ex)
			score -= 20
		}
	}

	score = max(0, min(100, score))
	if len(notes) == 0 {
		notes = append(notes, "基准分，无显著命中项")
	}
	return ScoreResult{Score: score, Detail: strings.Join(notes, "；")}
}

// ParseYears 从经验文本解析年数下限。
func ParseYears(s string) int {
	if m := reYear.FindStringSubmatch(s); len(m) == 3 {
		v, _ := strconv.Atoi(m[1])
		return v
	}
	if n, ok := ParseAge(s); ok && n <= 40 {
		return n
	}
	return 0
}

func hitWords(text string, words []string) []string {
	out := []string{}
	for _, w := range words {
		if w == "" {
			continue
		}
		if strings.Contains(text, strings.ToLower(w)) {
			out = append(out, w)
		}
	}
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func itoa(n int) string { return strconv.Itoa(n) }
