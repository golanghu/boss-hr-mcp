// Package store 使用纯 Go SQLite 驱动持久化候选人、岗位模板、任务与审计。
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
	_ "modernc.org/sqlite"
)

// Store 包装数据库句柄。
type Store struct{ db *sql.DB }

// Open 打开数据库并建表。
func Open() (*Store, error) {
	db, err := sql.Open("sqlite", config.DBPath()+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	ddl := []string{`
CREATE TABLE IF NOT EXISTS candidates (
  expect_id TEXT PRIMARY KEY,
  name TEXT, age TEXT, age_num INTEGER, age_known INTEGER DEFAULT 0,
  experience TEXT, education TEXT, salary TEXT, salary_max_k INTEGER DEFAULT 0,
  company TEXT, title TEXT, school TEXT, major TEXT, skills TEXT,
  job_status TEXT, expect_city TEXT, full_text TEXT,
  geek_id TEXT, lid TEXT, jid TEXT,
  share_url TEXT DEFAULT '', screenshots TEXT, share_card TEXT,
  status TEXT DEFAULT 'new', score INTEGER DEFAULT 0, score_detail TEXT,
  source_keyword TEXT, first_seen TEXT, last_updated TEXT,
  filtered_age INTEGER DEFAULT 0
)`, `
CREATE TABLE IF NOT EXISTS profiles (
  id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, payload TEXT NOT NULL,
  created_at TEXT, updated_at TEXT
)`, `
CREATE TABLE IF NOT EXISTS tasks (
  id TEXT PRIMARY KEY, status TEXT, keywords TEXT, done_keywords INTEGER,
  total_keywords INTEGER, stage TEXT, message TEXT, created_at TEXT, updated_at TEXT
)`, `
CREATE TABLE IF NOT EXISTS audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT, action TEXT, target TEXT,
  detail TEXT, created_at TEXT
)`,
		`CREATE INDEX IF NOT EXISTS idx_candidates_status ON candidates(status)`,
		`CREATE INDEX IF NOT EXISTS idx_candidates_first_seen ON candidates(first_seen)`,
	}
	for _, q := range ddl {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

func now() string   { return time.Now().Format(time.RFC3339) }
func today() string { return time.Now().Format("2006-01-02") }

// HasCandidate 判断候选人是否已存在（去重键 expectId）。
func (s *Store) HasCandidate(expectID string) bool {
	var n int
	err := s.db.QueryRow(`SELECT 1 FROM candidates WHERE expect_id=?`, expectID).Scan(&n)
	return err == nil
}

// AddCandidate 插入候选人，重复则忽略。
func (s *Store) AddCandidate(c *domain.Candidate, sourceKeyword string) (bool, error) {
	if c.ExpectID == "" {
		return false, errors.New("缺少 expectId")
	}
	if s.HasCandidate(c.ExpectID) {
		return false, nil
	}
	c.Status = domain.StatusNew
	c.SourceWord = sourceKeyword
	c.FirstSeen = today()
	c.LastUpdated = now()
	skills, _ := json.Marshal(c.Skills)
	shots, _ := json.Marshal(c.Screenshots)
	_, err := s.db.Exec(`INSERT INTO candidates (
		expect_id,name,age,age_num,age_known,experience,education,salary,salary_max_k,
		company,title,school,major,skills,job_status,expect_city,full_text,
		geek_id,lid,jid,share_url,screenshots,share_card,status,score,score_detail,
		source_keyword,first_seen,last_updated)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ExpectID, c.Name, c.Age, c.AgeNum, boolInt(c.AgeKnown), c.Experience, c.Education,
		c.Salary, c.SalaryMaxK, c.Company, c.Title, c.School, c.Major, string(skills),
		c.JobStatus, c.ExpectCity, c.FullText, c.GeekID, c.Lid, c.Jid, c.ShareURL,
		string(shots), c.ShareCard, c.Status, c.Score, c.ScoreDetail, c.SourceWord,
		c.FirstSeen, c.LastUpdated)
	return err == nil, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpdateCandidate 更新指定字段，并维护状态迁移校验。
func (s *Store) UpdateCandidate(expectID string, fields map[string]any) (bool, error) {
	cur, err := s.GetCandidate(expectID)
	if err != nil {
		return false, err
	}
	if cur == nil {
		return false, nil
	}
	if ns, ok := fields["status"].(string); ok && ns != cur.Status {
		if !domain.CanTransition(cur.Status, ns) {
			return false, fmt.Errorf("不允许从 %s 迁移到 %s", cur.Status, ns)
		}
	}
	sets, args := []string{}, []any{}
	for k, v := range fields {
		if k == "skills" || k == "screenshots" {
			b, _ := json.Marshal(v)
			v = string(b)
		}
		sets = append(sets, k+"=?")
		args = append(args, v)
	}
	sets = append(sets, "last_updated=?")
	args = append(args, now(), expectID)
	_, err = s.db.Exec(`UPDATE candidates SET `+strings.Join(sets, ",")+` WHERE expect_id=?`, args...)
	return err == nil, err
}

// GetCandidate 按 expectId 读取候选人。
func (s *Store) GetCandidate(expectID string) (*domain.Candidate, error) {
	row := s.db.QueryRow(`SELECT expect_id,name,age,age_num,age_known,experience,education,
		salary,salary_max_k,company,title,school,major,skills,job_status,expect_city,
		full_text,geek_id,lid,jid,share_url,screenshots,share_card,status,score,
		score_detail,source_keyword,first_seen,last_updated FROM candidates WHERE expect_id=?`, expectID)
	c, err := scanCandidate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

type scanner interface{ Scan(dest ...any) error }

func scanCandidate(row scanner) (*domain.Candidate, error) {
	var c domain.Candidate
	var skills, shots string
	var ageKnown int
	err := row.Scan(&c.ExpectID, &c.Name, &c.Age, &c.AgeNum, &ageKnown, &c.Experience,
		&c.Education, &c.Salary, &c.SalaryMaxK, &c.Company, &c.Title, &c.School, &c.Major,
		&skills, &c.JobStatus, &c.ExpectCity, &c.FullText, &c.GeekID, &c.Lid, &c.Jid,
		&c.ShareURL, &shots, &c.ShareCard, &c.Status, &c.Score, &c.ScoreDetail,
		&c.SourceWord, &c.FirstSeen, &c.LastUpdated)
	if err != nil {
		return nil, err
	}
	c.AgeKnown = ageKnown == 1
	_ = json.Unmarshal([]byte(skills), &c.Skills)
	_ = json.Unmarshal([]byte(shots), &c.Screenshots)
	return &c, nil
}

// QueryFilter 数据库查询条件。
type QueryFilter struct {
	Status             string
	Keyword            string
	HasShareURL        *bool
	DateFrom           string
	Limit              int
	IncludeAgeFiltered bool
}

// QueryCandidates 组合条件查询。
func (s *Store) QueryCandidates(f QueryFilter) ([]*domain.Candidate, error) {
	where, args := []string{}, []any{}
	if f.Status != "" {
		where = append(where, "status=?")
		args = append(args, f.Status)
	} else if !f.IncludeAgeFiltered {
		where = append(where, "status<>?")
		args = append(args, domain.StatusFilteredAge)
	}
	if f.Keyword != "" {
		where = append(where, "source_keyword=?")
		args = append(args, f.Keyword)
	}
	if f.HasShareURL != nil {
		if *f.HasShareURL {
			where = append(where, "share_url<>''")
		} else {
			where = append(where, "share_url=''")
		}
	}
	if f.DateFrom != "" {
		where = append(where, "first_seen>=?")
		args = append(args, f.DateFrom)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT expect_id,name,age,age_num,age_known,experience,education,
		salary,salary_max_k,company,title,school,major,skills,job_status,expect_city,
		full_text,geek_id,lid,jid,share_url,screenshots,share_card,status,score,
		score_detail,source_keyword,first_seen,last_updated FROM candidates`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY score DESC, first_seen DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Stats 统计信息。
func (s *Store) Stats() (map[string]int, error) {
	m := map[string]int{}
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM candidates GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		m[st] = n
		total += n
	}
	m["total"] = total
	return m, nil
}

// SaveProfile 保存或更新岗位模板。
func (s *Store) SaveProfile(p *config.Profile) error {
	if p.ID == "" {
		p.ID = fmt.Sprintf("p_%d", time.Now().UnixNano())
	}
	if p.CreatedAt == "" {
		p.CreatedAt = now()
	}
	p.UpdatedAt = now()
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO profiles(id,name,payload,created_at,updated_at) VALUES(?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET payload=excluded.payload, updated_at=excluded.updated_at`,
		p.ID, p.Name, string(b), p.CreatedAt, p.UpdatedAt)
	return err
}

// GetProfile 按名称读取模板。
func (s *Store) GetProfile(name string) (*config.Profile, error) {
	var payload string
	err := s.db.QueryRow(`SELECT payload FROM profiles WHERE name=?`, name).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p config.Profile
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// ListProfiles 列出全部模板名称。
func (s *Store) ListProfiles() ([]string, error) {
	rows, err := s.db.Query(`SELECT name FROM profiles ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// SaveTask 保存任务检查点。
func (s *Store) SaveTask(t *domain.Task) error {
	if t.CreatedAt == "" {
		t.CreatedAt = now()
	}
	t.UpdatedAt = now()
	_, err := s.db.Exec(`INSERT INTO tasks(id,status,keywords,done_keywords,total_keywords,stage,message,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,
		done_keywords=excluded.done_keywords,stage=excluded.stage,message=excluded.message,updated_at=excluded.updated_at`,
		t.ID, t.Status, t.Keywords, t.DoneKeywords, t.TotalKeywords, t.Stage, t.Message, t.CreatedAt, t.UpdatedAt)
	return err
}

// LatestTask 读取最近一次任务。
func (s *Store) LatestTask() (*domain.Task, error) {
	t := &domain.Task{}
	err := s.db.QueryRow(`SELECT id,status,keywords,done_keywords,total_keywords,stage,message,created_at,updated_at
		FROM tasks ORDER BY updated_at DESC LIMIT 1`).Scan(&t.ID, &t.Status, &t.Keywords,
		&t.DoneKeywords, &t.TotalKeywords, &t.Stage, &t.Message, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

// Audit 记录副作用操作，便于追溯。
func (s *Store) Audit(action, target, detail string) error {
	_, err := s.db.Exec(`INSERT INTO audit(action,target,detail,created_at) VALUES(?,?,?,?)`,
		action, target, detail, now())
	return err
}
