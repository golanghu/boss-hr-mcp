// 招聘助手 MCP Server：stdio 服务 + Windows 安装辅助命令。
package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/golanghu/boss-hr-mcp/internal/config"
	"github.com/golanghu/boss-hr-mcp/internal/mcpserver"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "install-workbuddy":
		if err := installWorkBuddy(); err != nil {
			fmt.Fprintln(os.Stderr, "安装 WorkBuddy 配置失败:", err)
			os.Exit(1)
		}
		fmt.Println("已写入 WorkBuddy MCP 配置。请在 WorkBuddy 的连接器界面点“信任”启用。")
	case "doubao-guide":
		if err := doubaoGuide(); err != nil {
			fmt.Fprintln(os.Stderr, "生成豆包接入说明失败:", err)
			os.Exit(1)
		}
	case "doctor":
		fmt.Printf("招聘助手 v0.1.0\nGo: %s\n数据目录: %s\n", runtime.Version(), config.RootDir())
	case "serve", "":
		s, err := mcpserver.New()
		if err != nil {
			fmt.Fprintln(os.Stderr, "初始化失败:", err)
			os.Exit(1)
		}
		if err := s.RunStdio(); err != nil {
			fmt.Fprintln(os.Stderr, "MCP 服务错误:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "未知命令:", cmd)
		os.Exit(1)
	}
}

func exePath() string {
	p, err := os.Executable()
	if err != nil {
		return "boss-mcp.exe"
	}
	return p
}

func installWorkBuddy() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".workbuddy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "mcp.json")
	cfg := map[string]any{}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return fmt.Errorf("现有 mcp.json 不是合法 JSON: %w", err)
		}
	}
	servers, ok := cfg["mcpServers"].(map[string]any)
	if !ok {
		servers = map[string]any{}
	}
	servers["boss-recruiter"] = map[string]any{
		"command": exePath(),
		"args":    []string{"serve"},
		"env":     map[string]string{"NO_PROXY": "localhost,127.0.0.1"},
	}
	cfg["mcpServers"] = servers
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func doubaoGuide() error {
	path := filepath.Join(config.RootDir(), "豆包接入说明.html")
	exe := html.EscapeString(exePath())
	page := `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<title>豆包接入说明 · 招聘助手</title><style>
body{font-family:"Microsoft YaHei",sans-serif;max-width:760px;margin:40px auto;color:#1f2937;line-height:1.8}
h1{color:#2563eb} code{background:#f3f4f6;padding:2px 8px;border-radius:4px;display:inline-block}
.step{background:#f9fafb;border-left:4px solid #2563eb;padding:12px 18px;margin:14px 0}
.b{font-weight:bold}</style></head><body>
<h1>豆包接入招聘助手（只需 3 步）</h1>
<div class="step"><span class="b">第 1 步：</span>先登录豆包桌面客户端（未登录时看不到左侧菜单）。</div>
<div class="step"><span class="b">第 2 步：</span>点左侧菜单「<span class="b">插件 · 技能</span>」→ 页面上方选「<span class="b">技能</span>」标签 → 点右上角「<span class="b">+ 添加</span>」→ 在下拉菜单里选「<span class="b">新建自定义连接器</span>」。</div>
<div class="step"><span class="b">第 3 步：</span>在弹出的表单里按下面填写，然后点「保存」：<br>
服务器名称：<code>招聘助手</code><br>
传输类型：<code>STDIO</code><br>
命令：<code>` + exe + `</code><br>
参数：<code>serve</code><br>
环境变量：不用填（旁边如果出现「+ 添加」，不要点）</div>
<p>保存后如提示“连接器运行失败”，到「我的技能」→「连接器」里点一次「重新启动」即可。</p>
<p>接好后，在豆包里直接说：<code>帮我找北京的 AI 产品经理，20-30K，3-5 年，27-35 岁，整理 Top 15</code></p>
<p class="b">注意：此连接器只能在本机使用，无需联网上传任何数据。</p>
</body></html>`
	if err := os.WriteFile(path, []byte(page), 0o644); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		_ = cmd.Start()
	}
	fmt.Println("已生成豆包接入说明：", path)
	return nil
}
