package filter

import (
	"testing"

	"github.com/golanghu/boss-hr-mcp/internal/domain"
)

func TestParseAge(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"27岁", 27, true},
		{"35岁", 35, true},
		{"未知", 0, false},
		{"", 0, false},
		{"99岁", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseAge(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseAge(%q) = (%d,%v), want (%d,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseSalary(t *testing.T) {
	if got := ParseSalaryMaxK("20-30K"); got != 30 {
		t.Errorf("max salary = %d, want 30", got)
	}
	if got := ParseSalaryMinK("20-30K"); got != 20 {
		t.Errorf("min salary = %d, want 20", got)
	}
	if got := ParseSalaryMaxK("面议"); got != 0 {
		t.Errorf("面议 = %d, want 0", got)
	}
}

func TestNormalizeExperience(t *testing.T) {
	if got := NormalizeExperience("三年"); got != "3-5年" {
		t.Errorf("normalize = %q", got)
	}
	if got := NormalizeExperience("3-5年"); got != "3-5年" {
		t.Errorf("normalize = %q", got)
	}
	if got := NormalizeExperience("应届生"); got != "在校/应届" {
		t.Errorf("normalize = %q", got)
	}
}

func TestApplyAgeFilter(t *testing.T) {
	// 用户确认：未指定年龄时不过滤
	c := &domain.Candidate{Age: "25岁"}
	if ApplyAgeFilter(c, 0, 0) {
		t.Error("no bound should not filter")
	}
	if !c.AgeKnown || c.AgeNum != 25 {
		t.Errorf("age parse failed: %+v", c)
	}
	// 指定范围后越界过滤
	if !ApplyAgeFilter(&domain.Candidate{Age: "25岁"}, 27, 35) {
		t.Error("age 25 should be filtered by 27-35")
	}
	// 年龄未知保留并标注
	u := &domain.Candidate{Age: ""}
	if ApplyAgeFilter(u, 27, 35) {
		t.Error("unknown age should be kept")
	}
	if u.AgeKnown {
		t.Error("unknown age should be marked unknown")
	}
}

func TestCityCode(t *testing.T) {
	if CityCode("北京") != "101010100" {
		t.Error("beijing code mismatch")
	}
	if CityCode("火星") != "" {
		t.Error("unknown city should return empty")
	}
}
