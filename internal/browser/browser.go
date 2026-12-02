// Package browser 负责连接或启动已登录的 Chrome，并提供登录态与验证码检测。
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-rod/rod"
	"github.com/golanghu/boss-hr-mcp/internal/config"
)

// Browser 包装 rod 浏览器与当前标签页。
type Browser struct {
	mu     sync.Mutex
	rod    *rod.Browser
	page   *rod.Page
	cancel context.CancelFunc
}

// New 创建未连接的实例。
func New() *Browser { return &Browser{} }

// Connect 优先连接已开启调试端口的 Chrome，否则用持久化 profile 启动。
func (b *Browser) Connect() error {
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	ws := detectCDP()
	if ws == "" {
		chrome := findChrome()
		if chrome == "" {
			return errors.New("N Chrome_NOT_FOUND: 没有找到 Chrome，请先安装 Chrome 浏览器")
		}
		var err error
		ws, err = launchChrome(chrome)
		if err != nil {
			return fmt.Errorf("启动 Chrome 失败: %w", err)
		}
	}
	b.rod = rod.New().Context(ctx).ControlURL(ws).MustConnect()
	pages, err := b.rod.Pages()
	if err != nil || len(pages) == 0 {
		b.page = b.rod.MustPage()
		return nil
	}
	b.page = pages[0]
	return nil
}

// launchChrome 直接启动 Chrome 并等待调试端口就绪。
// 不使用 rod 的 launcher/leakless，因为 leakless.exe 常被 Windows Defender 误报为病毒，
// 对不懂开发的 HR 来说无法自行加白名单。DETACHED_PROCESS 让 Chrome 在 MCP 进程退出后继续存活。
func launchChrome(chrome string) (string, error) {
	args := []string{
		"--user-data-dir=" + config.ChromeProfileDir(),
		"--remote-debugging-port=" + fmt.Sprint(config.CDPPort),
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=Translate,MediaRouter",
		"--remote-allow-origins=*", // Chrome 111+ 要求显式允许 CDP WebSocket 来源，否则连接被 403 拒绝
	}
	cmd := exec.Command(chrome, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008} // DETACHED_PROCESS
	// 过滤掉 WorkBuddy/父进程注入的代理环境变量，否则 Chrome 会把招聘站流量
	// 送到本地代理（如 127.0.0.1:7554）并被切断，报 ERR_CONNECTION_CLOSED。
	// 清空后 Chrome 自动使用 Windows 系统代理设置（公司代理/VPN 仍可用）。
	env := make([]string, 0, len(os.Environ()))
	for _, e := range os.Environ() {
		lower := strings.ToLower(e)
		if strings.HasPrefix(lower, "http_proxy=") ||
			strings.HasPrefix(lower, "https_proxy=") ||
			strings.HasPrefix(lower, "all_proxy=") {
			continue
		}
		env = append(env, e)
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return "", err
	}
	// 等调试端口起来，最多 15 秒。
	for i := 0; i < 60; i++ {
		if ws := detectCDP(); ws != "" {
			return ws, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return "", errors.New("Chrome 已启动但调试端口未就绪，请检查是否被安全软件拦截")
}

func detectCDP() string {
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", config.CDPPort))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	var v struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.WebSocketDebuggerURL
}

func findChrome() string {
	candidates := []string{}
	if p := os.Getenv("PROGRAMFILES"); p != "" {
		candidates = append(candidates, filepath.Join(p, "Google", "Chrome", "Application", "chrome.exe"))
	}
	if p := os.Getenv("PROGRAMFILES(X86)"); p != "" {
		candidates = append(candidates, filepath.Join(p, "Google", "Chrome", "Application", "chrome.exe"))
	}
	if p := os.Getenv("LOCALAPPDATA"); p != "" {
		candidates = append(candidates, filepath.Join(p, "Google", "Chrome", "Application", "chrome.exe"))
	}
	candidates = append(candidates,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	)
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Page 返回当前标签页。
func (b *Browser) Page() (*rod.Page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.page == nil {
		return nil, errors.New("NEED_LOGIN: 浏览器尚未连接，请稍后重试")
	}
	return b.page, nil
}

// EnsureBossPage 确保在招聘者后台页面。
func (b *Browser) EnsureBossPage() error {
	p, err := b.Page()
	if err != nil {
		return err
	}
	u, err := p.Eval(`() => location.href`)
	if err != nil {
		return err
	}
	if !strings.Contains(u.Value.String(), "zhipin.com") {
		if err := p.Navigate(config.BOSSSearchURL); err != nil {
			return err
		}
		time.Sleep(2 * time.Second)
	}
	return nil
}

// IsLoggedIn 判断登录态；未登录时返回引导语。
func (b *Browser) IsLoggedIn() (bool, string) {
	p, err := b.Page()
	if err != nil {
		return false, err.Error()
	}
	if err := b.EnsureBossPage(); err != nil {
		return false, err.Error()
	}
	res, err := p.Eval(`() => {
		const u = location.href;
		if (u.includes('/login') || u.includes('/web/user') || u.includes('bticket')) return false;
		if (u.includes('/web/boss/') || u.includes('/web/chat/')) return true;
		return !!(document.querySelector('.user-nav, .btn-post-job, .nav-figure, .menu-list'));
	}`)
	if err != nil {
		return false, "无法读取登录状态：" + err.Error()
	}
	if !res.Value.Bool() {
		return false, "NEED_LOGIN: 请在弹出的浏览器里扫码登录 BOSS 直聘招聘者账号，完成后回复“好了”"
	}
	return true, ""
}

// CheckVerification 检测安全验证；命中时截图并返回提示。
func (b *Browser) CheckVerification() (string, bool) {
	p, err := b.Page()
	if err != nil {
		return "", false
	}
	sel := config.SelectorsNow().VerifyMarks
	js := `(s) => {
		for (const el of document.querySelectorAll(s)) {
			if (el && el.offsetWidth > 0) return true;
		}
		const t = document.body ? document.body.innerText : '';
		return t.includes('安全验证') || t.includes('滑动验证') || t.includes('请完成验证');
	}`
	res, err := p.Eval(js, sel)
	if err != nil || !res.Value.Bool() {
		return "", false
	}
	path := filepath.Join(config.RootDir(), "安全验证截图.png")
	if shot, err := p.Screenshot(false, nil); err == nil {
		_ = os.WriteFile(path, shot, 0o600)
	}
	return path, true
}

// RandomDelay 模拟人类操作节奏（2-5 秒）。
func RandomDelay() {
	d := time.Duration(2000+rand.Intn(3000)) * time.Millisecond
	time.Sleep(d)
}

// CleanupDialogs 关闭残留弹窗，避免点击被遮挡。
func (b *Browser) CleanupDialogs() {
	p, err := b.Page()
	if err != nil {
		return
	}
	_, _ = p.Eval(`() => {
		document.querySelectorAll('div.dialog-wrap, .boss-layer__wrapper, .boss-popup__wrapper')
			.forEach(el => el.remove());
	}`)
	time.Sleep(200 * time.Millisecond)
}

// Rod 返回底层浏览器句柄，供 PDF 渲染复用。
func (b *Browser) Rod() (*rod.Browser, error) {
	if b.rod == nil {
		return nil, errors.New("NEED_LOGIN: 浏览器尚未连接")
	}
	return b.rod, nil
}

// Close 断开连接但不关闭用户的 Chrome。
func (b *Browser) Close() {
	if b.cancel != nil {
		b.cancel()
	}
}
