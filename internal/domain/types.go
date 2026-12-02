// Package domain 定义候选人、任务、工具返回结构等核心类型。
package domain

import "encoding/json"

// 候选人状态机。
const (
	StatusNew         = "new"
	StatusViewed      = "viewed"
	StatusFilteredAge = "filtered_age"
	StatusShortlisted = "shortlisted"
	StatusGreeted     = "greeted"
	StatusRejected    = "rejected"
)

// 合法状态迁移；打招呼前必须显式确认。
var allowedTransitions = map[string][]string{
	StatusNew:         {StatusViewed, StatusFilteredAge, StatusRejected},
	StatusViewed:      {StatusShortlisted, StatusRejected, StatusGreeted},
	StatusFilteredAge: {StatusRejected},
	StatusShortlisted: {StatusGreeted, StatusRejected},
	StatusGreeted:     {},
	StatusRejected:    {StatusNew},
}

// CanTransition 校验状态迁移是否合法。
func CanTransition(from, to string) bool {
	if from == to {
		return true
	}
	for _, s := range allowedTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Candidate 抓取与评分后的候选人记录。
type Candidate struct {
	Index       int      `json:"index"`
	ExpectID    string   `json:"expectId"`
	Name        string   `json:"name"`
	Age         string   `json:"age"`
	AgeNum      int      `json:"age_num"`
	AgeKnown    bool     `json:"age_known"`
	Experience  string   `json:"experience"`
	Education   string   `json:"education"`
	Salary      string   `json:"salary"`
	SalaryMaxK  int      `json:"salary_max_k"`
	Company     string   `json:"company"`
	Title       string   `json:"title"`
	School      string   `json:"school"`
	Major       string   `json:"major"`
	Skills      []string `json:"skills"`
	JobStatus   string   `json:"jobStatus"`
	ExpectCity  string   `json:"expectCity"`
	FullText    string   `json:"fullText"`
	GeekID      string   `json:"geekId"`
	Lid         string   `json:"lid"`
	Jid         string   `json:"jid"`
	ShareURL    string   `json:"share_url"`
	Screenshots []string `json:"screenshots"`
	ShareCard   string   `json:"share_card"`
	Status      string   `json:"status"`
	Score       int      `json:"score"`
	ScoreDetail string   `json:"score_detail"`
	SourceWord  string   `json:"source_keyword"`
	FirstSeen   string   `json:"first_seen"`
	LastUpdated string   `json:"last_updated"`
}

// Task 记录一次流水线任务的检查点。
type Task struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Keywords      string `json:"keywords"`
	DoneKeywords  int    `json:"done_keywords"`
	TotalKeywords int    `json:"total_keywords"`
	Stage         string `json:"stage"`
	Message       string `json:"message"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// Result 是所有 MCP 工具的统一返回结构。
type Result struct {
	Code        string `json:"code"`
	UserMessage string `json:"user_message"`
	Suggestion  string `json:"suggestion,omitempty"`
	Data        any    `json:"data,omitempty"`
}

// OK 构造成功结果。
func OK(message string, data any) Result {
	return Result{Code: "OK", UserMessage: message, Data: data}
}

// Err 构造带恢复建议的错误结果。
func Err(code, message, suggestion string) Result {
	return Result{Code: code, UserMessage: message, Suggestion: suggestion}
}

// ToJSON 便于工具层统一序列化。
func (r Result) ToJSON() string {
	b, _ := json.Marshal(r)
	return string(b)
}

// ViewResult 简历查看结果。
type ViewResult struct {
	ExpectID    string   `json:"expect_id"`
	Name        string   `json:"name"`
	Screenshots []string `json:"screenshots"`
	ShareURL    string   `json:"share_url"`
	ShareCard   string   `json:"share_card"`
	Pages       int      `json:"pages"`
	Warning     string   `json:"warning,omitempty"`
}

// SearchStats 搜索统计，控制返回体积。
type SearchStats struct {
	Fetched     int `json:"fetched"`
	New         int `json:"new"`
	Duplicates  int `json:"duplicates"`
	AgeFiltered int `json:"age_filtered"`
	AgeUnknown  int `json:"age_unknown"`
	Cumulative  int `json:"cumulative"`
}
