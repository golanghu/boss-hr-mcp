// Package source 实现 BOSS 直聘招聘者 SPA 的页面适配。
package source

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/golanghu/boss-hr-mcp/internal/browser"
	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/domain"
	"github.com/golanghu/boss-hr-mcp/internal/filter"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// Boss 招聘者端页面适配器。
type Boss struct{ b *browser.Browser }

// New 创建适配器。
func New(b *browser.Browser) *Boss { return &Boss{b: b} }

// extractCardsJS 从 iframe 内的候选人卡片提取结构化字段。
const extractCardsJS = `() => {
	const sels = window.__bossSels || {};
	const cardSel = sels.geek_card || 'li.geek-info-card';
	const linkSel = sels.contact_link || 'a[data-contact]';
	const cards = document.querySelectorAll(cardSel);
	const results = [];
	for (let idx = 0; idx < cards.length; idx++) {
		const card = cards[idx];
		const text = card.innerText || '';
		const link = card.querySelector(linkSel);
		const lines = text.split('\n').map(l => l.trim()).filter(l => l);
		const name = lines[0] || '未知';
		let age = '', experience = '', education = '', jobStatus = '', salary = '';
		for (const line of lines) {
			const parts = line.split(/\s{2,}/);
			if (parts.length >= 3) {
				for (const part of parts) {
					if (part.includes('岁')) age = part;
					else if (part.includes('年')) experience = part;
					else if (['本科','硕士','博士','大专','高中'].some(e => part.includes(e))) education = part;
					else if (part.includes('离职') || part.includes('在职') || part.includes('到岗')) jobStatus = part;
					else if (part.includes('K') || part.includes('k') || part.includes('面议') || part.includes('薪')) salary = part;
				}
				if (age || experience) break;
			}
		}
		const skillEls = card.querySelectorAll('.rcd-tags span, .tag-item, [class*="tag"]');
		const skills = Array.from(skillEls).map(el => el.innerText.trim()).filter(s => s.length > 0 && s.length < 20);
		let expectCity = '';
		for (const key of ['期望城市', '期望']) {
			const i = lines.indexOf(key);
			if (i >= 0 && lines[i+1]) { expectCity = lines[i+1]; break; }
		}
		let company = '', title = '';
		const posIdx = lines.indexOf('职位');
		if (posIdx >= 0) { company = lines[posIdx+1] || ''; title = lines[posIdx+2] || ''; }
		let school = '', major = '';
		const eduIdx = lines.indexOf('院校');
		if (eduIdx >= 0) { school = lines[eduIdx+1] || ''; major = lines[eduIdx+2] || ''; }
		results.push({
			index: idx, name, age, experience, education, jobStatus, salary,
			skills: skills.slice(0, 8), expectCity, company, title, school, major,
			expectId: link ? (link.getAttribute('data-expect') || '') : '',
			geekId: link ? (link.getAttribute('data-geekid') || '') : '',
			lid: link ? (link.getAttribute('data-lid') || '') : '',
			jid: link ? (link.getAttribute('data-jid') || '') : '',
			fullText: text.slice(0, 800)
		});
	}
	return results;
}`

// applyFiltersJS 尽量在页面上点选城市/经验/薪资筛选条件。
const applyFiltersJS = `(cfg) => {
	const clicks = [];
	const clickByText = (text, scope) => {
		if (!text) return false;
		const nodes = document.querySelectorAll(scope || 'span, a, li, div');
		for (const el of nodes) {
			if (el.offsetWidth > 0 && (el.innerText || '').trim() === text) {
				el.click();
				return true;
			}
		}
		return false;
	};
	if (cfg.cityCode) clicks.push(['城市码', clickByText(cfg.city)]);
	if (cfg.experience) clicks.push(['经验', clickByText(cfg.experience)]);
	if (cfg.salary) clicks.push(['薪资', clickByText(cfg.salary)]);
	return clicks;
}`

func (s *Boss) getFrame(p *rod.Page) (*rod.Page, error) {
	sel := config.SelectorsNow()
	if menu, err := p.Element(sel.SearchMenu); err == nil {
		_ = menu.Click(proto.InputMouseButtonLeft, 1)
		time.Sleep(1200 * time.Millisecond)
	}
	el, err := p.Element(sel.SearchFrame)
	if err != nil {
		return nil, errors.New("SELECTOR_STALE: 没有找到搜索 iframe，招聘页面可能已更新")
	}
	frame, err := el.Frame()
	if err != nil {
		return nil, fmt.Errorf("无法进入搜索 iframe: %w", err)
	}
	// 让卡片提取 JS 也能读到当前选择器
	_, _ = frame.Eval(`(s) => { window.__bossSels = s; }`, config.SelectorsNow())
	return frame, nil
}

// Search 按关键词搜索，支持城市/经验/薪资筛选；年龄由 pipeline 层做硬过滤。
func (s *Boss) Search(ctx context.Context, req config.SearchRequest) ([]domain.Candidate, error) {
	p, err := s.b.Page()
	if err != nil {
		return nil, err
	}
	if err := s.b.EnsureBossPage(); err != nil {
		return nil, err
	}
	s.b.CleanupDialogs()
	frame, err := s.getFrame(p)
	if err != nil {
		return nil, err
	}
	input, err := frame.Element(config.SelectorsNow().SearchInput)
	if err != nil {
		return nil, errors.New("SELECTOR_STALE: 没有找到搜索输入框")
	}
	if err := input.Input(req.Keyword); err != nil {
		return nil, err
	}
	// 回车触发搜索；用 JS 事件兜底，避免焦点问题
	_, _ = frame.Eval(`(s) => {
		const el = document.querySelector(s);
		if (el) {
			el.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', code:'Enter', keyCode:13, which:13, bubbles:true}));
			el.dispatchEvent(new KeyboardEvent('keyup', {key:'Enter', code:'Enter', keyCode:13, which:13, bubbles:true}));
		}
	}`, config.SelectorsNow().SearchInput)
	time.Sleep(2500 * time.Millisecond)

	cardsSel := config.SelectorsNow().GeekCard
	if err := frame.WaitElementsMoreThan(cardsSel, 0); err != nil {
		if shot, ok := s.b.CheckVerification(); ok {
			return nil, fmt.Errorf("CAPTCHA: 页面弹出安全验证，截图：%s", shot)
		}
		return nil, errors.New("NO_RESULT: 没有找到候选人卡片，请确认已登录并检查关键词")
	}

	city := filter.CityCode(req.City)
	applied, _ := frame.Eval(applyFiltersJS, map[string]string{
		"city": req.City, "cityCode": city,
		"experience": filter.NormalizeExperience(req.Experience),
		"salary":     req.Salary,
	})
	_ = applied
	if len(applied.Value.String()) > 0 && strings.Contains(applied.Value.String(), "false") {
		// 筛选未完全命中时继续搜索，但记录提示；后续由评分阶段二次校验
		_ = os.Setenv("BOSS_FILTER_PARTIAL", "1")
	}

	count := req.Count
	if count <= 0 {
		count = 30
	}
	loaded := 0
	for round := 0; round < 25; round++ {
		res, err := frame.Eval(`(s) => document.querySelectorAll(s).length`, cardsSel)
		if err != nil {
			break
		}
		loaded = res.Value.Int()
		if loaded >= count {
			break
		}
		_, _ = frame.Eval(`() => { document.documentElement.scrollTop = document.documentElement.scrollHeight; }`)
		time.Sleep(1600 * time.Millisecond)
		res2, err := frame.Eval(`(s) => document.querySelectorAll(s).length`, cardsSel)
		if err == nil && res2.Value.Int() == loaded {
			break
		}
	}

	res, err := frame.Eval(extractCardsJS)
	if err != nil {
		return nil, fmt.Errorf("解析候选人卡片失败: %w", err)
	}
	var out []domain.Candidate
	if err := json.Unmarshal([]byte(res.Value.String()), &out); err != nil {
		return nil, fmt.Errorf("候选人数据格式错误: %w", err)
	}
	return out, nil
}

// VisibleExpectIDs 返回当前页可见的 expectId 列表。
func (s *Boss) VisibleExpectIDs(p *rod.Page) ([]string, error) {
	sel := config.SelectorsNow()
	el, err := p.Element(sel.SearchFrame)
	if err != nil {
		return nil, err
	}
	frame, err := el.Frame()
	if err != nil {
		return nil, err
	}
	res, err := frame.Eval(`(s) => Array.from(document.querySelectorAll(s))
		.map(a => a.getAttribute('data-expect')).filter(Boolean)`, sel.ContactLink)
	if err != nil {
		return nil, err
	}
	var ids []string
	_ = json.Unmarshal([]byte(res.Value.String()), &ids)
	return ids, nil
}

// ViewByIndex 点击第 N 张卡片，截图简历并提取分享链接。
func (s *Boss) ViewByIndex(ctx context.Context, index int) (domain.ViewResult, error) {
	p, err := s.b.Page()
	if err != nil {
		return domain.ViewResult{}, err
	}
	s.b.CleanupDialogs()
	sel := config.SelectorsNow()
	el, err := p.Element(sel.SearchFrame)
	if err != nil {
		return domain.ViewResult{}, errors.New("SELECTOR_STALE: 搜索 iframe 不可用，请先搜索")
	}
	frame, err := el.Frame()
	if err != nil {
		return domain.ViewResult{}, err
	}
	clicked, err := frame.Eval(`(i) => {
		const cards = document.querySelectorAll('a[data-contact]');
		if (i >= cards.length) return false;
		cards[i].click();
		return true;
	}`, index)
	if err != nil || !clicked.Value.Bool() {
		return domain.ViewResult{}, fmt.Errorf("NOT_FOUND: 索引 %d 超出范围", index)
	}
	time.Sleep(2200 * time.Millisecond)

	dialog, err := p.Element(sel.DialogBody)
	if err != nil {
		dialog, err = p.Element(sel.DialogActive)
	}
	if err != nil {
		return domain.ViewResult{}, errors.New("SELECTOR_STALE: 未找到简历弹窗")
	}

	shots := []string{}
	saveShot := func(step int) {
		b, err := dialog.Screenshot(proto.PageCaptureScreenshotFormatPng, 100)
		if err != nil {
			return
		}
		path := filepath.Join(config.ScreenshotDir(), fmt.Sprintf("resume_%d_p%d.png", index, step))
		if os.WriteFile(path, b, 0o600) == nil {
			shots = append(shots, path)
		}
	}
	saveShot(0)

	// Canvas 简历分段截图
	if rel, err := p.Element(sel.ResumeFrame); err == nil {
		if rframe, err := rel.Frame(); err == nil {
			info, err := rframe.Eval(`() => {
				const c = document.querySelector('canvas');
				if (!c || !c.parentElement) return null;
				return {canvasH: c.height, containerH: c.parentElement.clientHeight,
					styleH: parseInt(c.style.height) || 0};
			}`)
			if err == nil && info != nil {
				canvasH := info.Value.Get("canvasH").Int()
				containerH := info.Value.Get("containerH").Int()
				styleH := info.Value.Get("styleH").Int()
				if canvasH > containerH*2 && containerH > 0 {
					unit := styleH
					if unit <= 0 {
						unit = canvasH / 2
					}
					steps := unit / containerH
					if steps > 4 {
						steps = 4
					}
					for i := 1; i <= steps; i++ {
						_, _ = rframe.Eval(`(y) => {
							const c = document.querySelector('canvas');
							if (c) c.style.transform = 'translateY(-' + y + 'px)';
						}`, i*containerH)
						time.Sleep(450 * time.Millisecond)
						saveShot(i)
					}
					_, _ = rframe.Eval(`() => {
						const c = document.querySelector('canvas');
						if (c) c.style.transform = 'translateY(0px)';
					}`)
				}
			}
		}
	}

	ids := map[string]string{}
	if r, err := p.Eval(`() => {
		const el = document.querySelector('[data-geekid]');
		if (!el) return {};
		return {geekId: el.getAttribute('data-geekid') || '',
			expectId: el.getAttribute('data-expectid') || '',
			jid: el.getAttribute('data-jid') || ''};
	}`); err == nil {
		_ = json.Unmarshal([]byte(r.Value.String()), &ids)
	}

	shareURL, cardPath := s.extractShareLink(p, index)
	s.b.CleanupDialogs()

	name := ""
	if r, err := frame.Eval(`(i) => {
		const cards = document.querySelectorAll('li.geek-info-card');
		return cards[i] ? (cards[i].innerText || '').split('\n')[0] : '';
	}`, index); err == nil {
		name = r.Value.String()
	}
	vr := domain.ViewResult{
		ExpectID: ids["expectId"], Name: name, Screenshots: shots,
		ShareURL: shareURL, ShareCard: cardPath, Pages: len(shots),
	}
	if shareURL == "" {
		vr.Warning = "分享链接解码失败，已保存转发卡片图片；可直接把图片发给我识别"
	}
	return vr, nil
}

// ViewByExpectID 在当前页按 expectId 找到索引后查看。
func (s *Boss) ViewByExpectID(ctx context.Context, expectID string) (domain.ViewResult, error) {
	p, err := s.b.Page()
	if err != nil {
		return domain.ViewResult{}, err
	}
	ids, err := s.VisibleExpectIDs(p)
	if err != nil {
		return domain.ViewResult{}, err
	}
	for i, id := range ids {
		if id == expectID {
			return s.ViewByIndex(ctx, i)
		}
	}
	return domain.ViewResult{}, fmt.Errorf("NOT_FOUND: 候选人 %s 不在当前页面（共 %d 张卡片）", expectID, len(ids))
}

func (s *Boss) extractShareLink(p *rod.Page, index int) (string, string) {
	rel, err := p.Element(config.SelectorsNow().ResumeFrame)
	if err != nil {
		return "", ""
	}
	rframe, err := rel.Frame()
	if err != nil {
		return "", ""
	}
	size, err := rframe.Eval(`() => {
		const c = document.querySelector('canvas');
		return c ? {w: c.offsetWidth, h: c.offsetHeight} : null;
	}`)
	if err != nil || size == nil {
		return "", ""
	}
	w, h := size.Value.Get("w").Int(), size.Value.Get("h").Int()
	if w == 0 || h == 0 {
		return "", ""
	}
	bx, by := int(float64(w)*0.938), int(float64(h)*0.095)
	offsets := [][2]int{{0, 0}, {6, 0}, {-6, 0}, {0, 5}, {6, 5}}
	for _, off := range offsets {
		_, _ = rframe.Eval(`(p) => {
			const c = document.querySelector('canvas');
			if (!c) return;
			c.dispatchEvent(new MouseEvent('click', {
				clientX: p.x, clientY: p.y, bubbles: true
			}));
		}`, map[string]int{"x": bx + off[0], "y": by + off[1]})
		time.Sleep(500 * time.Millisecond)
		shown, _ := p.Eval(`() => {
			const els = document.querySelectorAll('.c-pay-4-another, .boss-popup__wrapper');
			for (const el of els) {
				if (el.offsetWidth > 0 && (el.innerText || '').includes('转发')) return true;
			}
			return false;
		}`)
		if shown != nil && shown.Value.Bool() {
			break
		}
	}
	_, _ = p.Eval(`() => {
		const items = document.querySelectorAll('.c-pay-4-another .item, .nav-list .item');
		for (const item of items) {
			if ((item.innerText || '').includes('转发至其他')) { item.click(); return; }
		}
	}`)
	time.Sleep(1500 * time.Millisecond)
	res, err := p.Eval(`(s) => {
		const img = document.querySelector(s);
		return img ? img.src : '';
	}`, config.SelectorsNow().ShareImage)
	if err != nil {
		return "", ""
	}
	src := res.Value.String()
	if !strings.HasPrefix(src, "data:image/") {
		return "", ""
	}
	parts := strings.SplitN(src, ",", 2)
	if len(parts) != 2 {
		return "", ""
	}
	bin, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ""
	}
	cardPath := filepath.Join(config.ScreenshotDir(), fmt.Sprintf("share_%d.png", index))
	_ = os.WriteFile(cardPath, bin, 0o600)
	img, err := png.Decode(bytes.NewReader(bin))
	if err != nil {
		return "", cardPath
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", cardPath
	}
	qr, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		return "", cardPath
	}
	return qr.GetText(), cardPath
}

// GreetByIndex 点击联系按钮打招呼；message 可选。
func (s *Boss) GreetByIndex(ctx context.Context, index int, message string) (map[string]any, error) {
	p, err := s.b.Page()
	if err != nil {
		return nil, err
	}
	s.b.CleanupDialogs()
	el, err := p.Element(config.SelectorsNow().SearchFrame)
	if err != nil {
		return nil, errors.New("SELECTOR_STALE: 搜索 iframe 不可用")
	}
	frame, err := el.Frame()
	if err != nil {
		return nil, err
	}
	ok, err := frame.Eval(`(i) => {
		const cards = document.querySelectorAll('a[data-contact]');
		if (i >= cards.length) return false;
		cards[i].click();
		return true;
	}`, index)
	if err != nil || !ok.Value.Bool() {
		return nil, fmt.Errorf("NOT_FOUND: 索引 %d 超出范围", index)
	}
	time.Sleep(2000 * time.Millisecond)
	ids := map[string]string{}
	if r, err := p.Eval(`() => {
		const el = document.querySelector('[data-geekid]');
		if (!el) return {};
		return {geekId: el.getAttribute('data-geekid') || '',
			expectId: el.getAttribute('data-expectid') || '',
			jid: el.getAttribute('data-jid') || ''};
	}`); err == nil {
		_ = json.Unmarshal([]byte(r.Value.String()), &ids)
	}
	btn, err := p.Element(config.SelectorsNow().GreetButton)
	if err != nil {
		s.b.CleanupDialogs()
		return map[string]any{"ids": ids}, errors.New("NOT_FOUND: 未找到“联系 Ta”按钮")
	}
	if err := btn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return nil, err
	}
	time.Sleep(2000 * time.Millisecond)
	if message != "" {
		_, _ = p.Eval(`(m) => {
			const el = document.querySelector('textarea, .chat-input, [contenteditable="true"]');
			if (!el) return;
			el.focus();
			if (el.isContentEditable) el.innerText = m;
			else el.value = m;
			el.dispatchEvent(new Event('input', {bubbles: true}));
			const send = document.querySelector('button:has-text("发送"), .btn-send');
			if (send) send.click();
		}`, message)
	}
	s.b.CleanupDialogs()
	return map[string]any{"ids": ids, "status": "success"}, nil
}
