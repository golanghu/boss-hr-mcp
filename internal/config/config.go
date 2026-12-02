// Package config 管理服务路径、默认选择器、评分权重与岗位模板结构。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const (
	BOSSBaseURL   = "https://www.zhipin.com"
	BOSSSearchURL = "https://www.zhipin.com/web/boss/recommend"
	CDPPort       = 9222
)

// Selectors 集中管理页面选择器，页面改版时优先改这里。
type Selectors struct {
	SearchMenu   string `yaml:"search_menu" json:"search_menu"`
	SearchFrame  string `yaml:"search_frame" json:"search_frame"`
	SearchInput  string `yaml:"search_input" json:"search_input"`
	GeekCard     string `yaml:"geek_card" json:"geek_card"`
	ContactLink  string `yaml:"contact_link" json:"contact_link"`
	DialogBody   string `yaml:"dialog_body" json:"dialog_body"`
	DialogActive string `yaml:"dialog_active" json:"dialog_active"`
	ResumeFrame  string `yaml:"resume_frame" json:"resume_frame"`
	ShareImage   string `yaml:"share_image" json:"share_image"`
	GreetButton  string `yaml:"greet_button" json:"greet_button"`
	VerifyMarks  string `yaml:"verify_marks" json:"verify_marks"`
}

// DefaultSelectors 来自参考仓库的实际 DOM 结构。
func DefaultSelectors() Selectors {
	return Selectors{
		SearchMenu:   "dl.menu-geeksearch",
		SearchFrame:  "#searchContent iframe",
		SearchInput:  "input.search-input",
		GeekCard:     "li.geek-info-card",
		ContactLink:  "a[data-contact]",
		DialogBody:   "div.boss-dialog__body",
		DialogActive: "div.dialog-wrap.active",
		ResumeFrame:  "iframe[src*='c-resume']",
		ShareImage:   "img.share-image",
		GreetButton:  "button.btn-getcontact, .btn-getcontact",
		VerifyMarks:  ".verify-wrap, .captcha, .slider-verify, [class*='verify'], [class*='captcha']",
	}
}

// Scoring 评分权重，0 分基准 + 各项加权。
type Scoring struct {
	Base            int `yaml:"base" json:"base"`
	DomainPerHit    int `yaml:"domain_per_hit" json:"domain_per_hit"`
	DomainMax       int `yaml:"domain_max" json:"domain_max"`
	TechPerHit      int `yaml:"tech_per_hit" json:"tech_per_hit"`
	TechMax         int `yaml:"tech_max" json:"tech_max"`
	Bonus           int `yaml:"bonus" json:"bonus"`
	Doctor          int `yaml:"doctor" json:"doctor"`
	Master          int `yaml:"master" json:"master"`
	SalaryLow       int `yaml:"salary_low" json:"salary_low"`
	SalaryMid       int `yaml:"salary_mid" json:"salary_mid"`
	SalaryHighPenal int `yaml:"salary_high_penalty" json:"salary_high_penalty"`
	ExpSweet        int `yaml:"exp_sweet" json:"exp_sweet"`
	ExpJuniorPenal  int `yaml:"exp_junior_penalty" json:"exp_junior_penalty"`
	LeaveReady      int `yaml:"leave_ready" json:"leave_ready"`
	MonthReady      int `yaml:"month_ready" json:"month_ready"`
}

// DefaultScoring 与参考仓库的评分口径保持一致。
func DefaultScoring() Scoring {
	return Scoring{
		Base: 50, DomainPerHit: 8, DomainMax: 24,
		TechPerHit: 6, TechMax: 24, Bonus: 10,
		Doctor: 8, Master: 4,
		SalaryLow: 6, SalaryMid: 3, SalaryHighPenal: -5,
		ExpSweet: 5, ExpJuniorPenal: -5,
		LeaveReady: 4, MonthReady: 2,
	}
}

// Profile 是 HR 的岗位模板；AgeMin/AgeMax 为 0 表示不过滤（用户确认的规则）。
type Profile struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	JobTitle     string   `json:"job_title"`
	Company      string   `json:"company"`
	Description  string   `json:"description"`
	City         string   `json:"city"`
	Experience   string   `json:"experience"`
	SalaryMinK   int      `json:"salary_min_k"`
	SalaryMaxK   int      `json:"salary_max_k"`
	AgeMin       int      `json:"age_min"`
	AgeMax       int      `json:"age_max"`
	Keywords     []string `json:"keywords"`
	MustHave     []string `json:"must_have"`
	NiceToHave   []string `json:"nice_to_have"`
	DomainWords  []string `json:"domain_words"`
	TechWords    []string `json:"tech_words"`
	BonusWords   []string `json:"bonus_words"`
	ExcludeState []string `json:"exclude_state"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
}

// SearchRequest 是一次搜索的入参，合并模板与对话覆盖项。
type SearchRequest struct {
	Keyword    string `json:"keyword"`
	City       string `json:"city"`
	Experience string `json:"experience"`
	Salary     string `json:"salary"`
	Count      int    `json:"count"`
	ProfileID  string `json:"profile_id"`
	AgeMin     int    `json:"age_min"`
	AgeMax     int    `json:"age_max"`
}

var (
	mu    sync.RWMutex
	sel   = DefaultSelectors()
	score = DefaultScoring()
)

// Selectors 返回当前选择器配置。
func SelectorsNow() Selectors { mu.RLock(); defer mu.RUnlock(); return sel }

// ScoringNow 返回当前评分权重。
func ScoringNow() Scoring { mu.RLock(); defer mu.RUnlock(); return score }

// LoadOverrides 从 JSON 文件覆盖选择器与评分配置（可选，不影响 HR）。
func LoadOverrides(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var v struct {
		Selectors *Selectors `json:"selectors"`
		Scoring   *Scoring   `json:"scoring"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if v.Selectors != nil {
		sel = *v.Selectors
	}
	if v.Scoring != nil {
		score = *v.Scoring
	}
	return nil
}

type paths struct {
	root, data, reports, shots, profile string
}

var p paths

func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	root := filepath.Join(home, "Documents", "招聘助手")
	p = paths{
		root:    root,
		data:    filepath.Join(root, "data"),
		reports: filepath.Join(root, "报告"),
		shots:   filepath.Join(root, "截图"),
		profile: filepath.Join(root, "chrome-profile"),
	}
	for _, d := range []string{p.root, p.data, p.reports, p.shots, p.profile} {
		_ = os.MkdirAll(d, 0o700)
	}
	_ = LoadOverrides(filepath.Join(p.data, "overrides.json"))
}

// RootDir 用户可见根目录。
func RootDir() string { return p.root }

// DataDir 数据库与内部文件目录。
func DataDir() string { return p.data }

// ReportDir PDF 报告目录。
func ReportDir() string { return p.reports }

// ScreenshotDir 简历截图目录。
func ScreenshotDir() string { return p.shots }

// ChromeProfileDir 持久化登录态的 Chrome 用户目录。
func ChromeProfileDir() string { return p.profile }

// DBPath SQLite 文件路径。
func DBPath() string { return filepath.Join(p.data, "recruiter.db") }
