package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golanghu/boss-hr-mcp/internal/domain"
)

func TestRenderHTMLFullVersion(t *testing.T) {
	shot := filepath.Join(t.TempDir(), "resume.png")
	if err := os.WriteFile(shot, []byte("fake-png"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := Data{
		Title: "候选人报告", Subtitle: "AI 产品经理", Date: "2026-11-26",
		JD: "岗位：AI 产品经理 | 工作地：北京", Conditions: "城市：北京；年龄：27-35 岁",
		Keywords: "AI产品经理、大模型", Total: 100, Shortlisted: 5, TopN: 1,
		Candidates: []*domain.Candidate{{
			Name: "张**", Age: "30岁", Score: 88, Company: "某某科技",
			ShareURL: "https://zpurl.cn/abc", FullText: "大模型产品经验",
			Screenshots: []string{shot}, ScoreDetail: "技术词命中 2 项 +12",
		}},
	}
	html, err := RenderHTML(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"候选人报告", "岗位说明", "本次搜索条件", "Top 1 候选人", "跟进状态", "候选人详情", "zpurl.cn", "data:image/png;base64"} {
		if !strings.Contains(html, want) {
			t.Errorf("report missing %q", want)
		}
	}
}
