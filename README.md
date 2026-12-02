# 招聘助手 MCP Server（Go 版 · M0）

一个面向**不懂开发的 HR** 的本地 MCP 服务：在 WorkBuddy 或豆包里说一句话，自动在 BOSS 直聘招聘者后台搜索候选人、抓取简历截图与永久链接、按条件过滤评分，并生成**一个可直接转发的 PDF 报告**。

> 当前版本为 M0（Windows 优先）。代码可在 Go 1.23+ 编译；不依赖 Python / Node / CGO。

## 已实现（M0）

- MCP STDIO 服务，9 个工具：`boss_setup`、`boss_status`、`boss_search`、`boss_list`、`boss_view`、`boss_screen`、`boss_report`、`boss_greet`、`boss_doctor`
- CDP 连接或自动启动 Chrome（持久化用户目录，登录一次长期有效）
- BOSS 招聘者 SPA 搜索：关键词、城市、经验、薪资条件
- 年龄硬过滤：HR 给范围才过滤；**年龄未知者保留并标注**
- 简历 Canvas 多页截图 + 二维码解码提取 `zpurl.cn` 永久链接；解码失败时保存转发卡片图片供 AI 识图
- SQLite（纯 Go 驱动，WAL）持久化：候选人去重、岗位模板、任务检查点、审计日志
- 规则评分与评分依据；打招呼需 `confirm=true` 二次确认
- 单一 PDF 报告：封面、岗位说明、搜索条件、Top 表格、跟进表、详情截图卡片，生成后自动打开
- Windows 安装资源：一键写入 WorkBuddy MCP 配置 + 生成豆包 STDIO 接入引导页

## 构建

```bat
build.bat
```

产物：
- `dist\boss-mcp.exe` —— Go 单文件服务
- `dist\招聘助手Setup.exe` —— Windows 一键安装包（由 Inno Setup 6/7 编译 `installer\install.iss` 生成）

若本机未装 Inno Setup，可先下载安装（本机已装在 `%LOCALAPPDATA%\InnoSetup6`）：

```bat
winget download --id JRSoftware.InnoSetup -e -s winget --accept-package-agreements --accept-source-agreements
```

也可手动编译：

```bat
go build -ldflags="-s -w" -o dist\boss-mcp.exe .
go test ./...
```

## 安装与客户端接入

1. 双击 `dist\招聘助手Setup.exe` 完成安装（安装器会自动执行 `boss-mcp.exe install-workbuddy` 与 `doubao-guide`）。
2. **WorkBuddy**：在连接器界面找到 `boss-recruiter`，点一次“信任”启用。
3. **豆包桌面客户端**：先登录豆包；按自动打开的“豆包接入说明”填写：
   - 服务器名称：`招聘助手`
   - 传输类型：`STDIO`
   - 命令：安装目录下的 `boss-mcp.exe`（绝对路径）
   - 参数：`serve`
   
   保存后若提示运行失败，到「我的技能」→「连接器」点一次“重新启动”。

手动命令：

```bat
boss-mcp.exe install-workbuddy   :: 写入 ~/.workbuddy/mcp.json
boss-mcp.exe doubao-guide        :: 生成并打开豆包接入说明
boss-mcp.exe serve               :: 以 MCP stdio 方式运行（默认）
boss-mcp.exe doctor              :: 打印环境信息
```

## HR 使用示例

```text
HR：帮我找北京的 AI 产品经理，20-30K，3-5 年，27-35 岁，重点看大模型和教育背景，整理 Top 15
AI：（首次）问岗位/城市/薪资/经验 → 调用 boss_setup 保存模板
AI：我理解你要的是：北京 / 20-30K / 3-5 年 / 27-35 岁，对吗？
HR：对
AI：正在搜索……已完成 6/6 个关键词，抓取 120 人，年龄过滤 18 人，正在查看简历和获取链接
AI：（遇验证）页面弹出安全验证，请手动完成后回复“继续”
HR：继续
AI：报告已生成并打开：Top15_AI产品经理_2026-11-26.pdf（可直接转发）
```

数据目录（自动创建）：

```text
<用户目录>\Documents\招聘助手\
├── data\recruiter.db         候选人、模板、任务、审计
├── 报告\                       PDF 报告
├── 截图\                       简历截图与转发卡片
└── chrome-profile\             持久化登录态
```

## 工具与返回结构

所有工具返回统一 JSON：`{code, user_message, suggestion, data}`。AI 客户端应把 `user_message` 直接念给 HR 听。

| 工具 | 说明 |
| --- | --- |
| `boss_setup` | 建立/切换岗位模板，年龄范围可为空（不过滤） |
| `boss_status` | 登录态、统计、上次任务进度 |
| `boss_search` | 搜索 + 四条件过滤 + 截图 + 链接，逐关键词落盘 |
| `boss_list` | 查询候选人（摘要） |
| `boss_view` | 按序号或 expectId 看简历 |
| `boss_screen` | 规则评分，Top N 标记候选 |
| `boss_report` | 生成并打开 PDF |
| `boss_greet` | 打招呼，必须 `confirm=true` |
| `boss_doctor` | 自检与诊断信息 |

## 已知限制（M0）

- **选择器尚未在真实 BOSS 页面上做端到端验证**：页面 DOM 与参考仓库一致时可工作；改版后需修改 `internal/config/config.go` 中的 `DefaultSelectors()`，或把 `configs/overrides.example.json` 复制为 `data/overrides.json` 后修改（无需重新编译）。
- 城市/经验/薪资筛选通过页面文本点选实现，若页面结构变化可能只部分生效；年龄过滤是抓取后过滤，不依赖平台筛选项。
- 未实现 OCR（截图直接内嵌 PDF）、LLM 语义评分、团队共享、定时搜索（属 P1/P2）。
- 仅 Windows 安装包；macOS 不在 M0。
- 请仅用于本人账号、低频率操作；验证码需人工完成，打招呼需逐次确认。

## 目录结构

```text
main.go                     CLI 入口与安装辅助命令
internal/config             路径、选择器、评分权重、模板结构
internal/domain             候选人/任务/统一返回结构
internal/store              SQLite 持久化
internal/filter             年龄/薪资/经验/城市解析与评分
internal/browser            CDP 连接、登录、验证码、随机延迟
internal/source             BOSS 页面适配、截图、二维码
internal/pipeline           搜索→过滤→查看→评分编排
internal/report             HTML→PDF、自动打开
internal/mcpserver          9 个 MCP 工具注册
installer/install.iss       Windows 安装包脚本
build.bat                   一键构建
configs/overrides.example.json  选择器/权重覆盖示例
```
