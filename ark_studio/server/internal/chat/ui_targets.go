// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// UITarget is one whitelisted UI destination the Assistant can search and
// locate for the user. Every target is kept in sync with ark_studio/web/js/
// (app.js, ui-mode.js, settings-tabs.js, views/settings.js, appearance-panel.js).
type UITarget struct {
	ID            string
	LabelEN       string
	LabelZH       string
	BreadcrumbEN  string
	BreadcrumbZH  string
	SummaryEN     string
	SummaryZH     string
	Keywords      []string
	Kind          string // "workspace" | "tab" | "settings"
	Workspace     string
	Detail        string
	Tab           string
	SettingsTab   string
	SettingsScope string
	Selector      string
	FullModeOnly  bool
	RequiresAdmin bool
}

// UITargets is the complete whitelisted UI & Settings registry.
var UITargets = []UITarget{
	// --- Workspaces & primary views ---
	{
		ID:           "view.home",
		LabelEN:      "Home",
		LabelZH:      "首页",
		BreadcrumbEN: "Home",
		BreadcrumbZH: "首页",
		SummaryEN:    "Project overview, starter prompts, activity feed and items waiting on you.",
		SummaryZH:    "项目总览、新手启动提示词、动态流与待处理事项。",
		Keywords:     []string{"home", "overview", "start", "onboarding", "feed", "starter", "首页", "主页", "总览", "引导", "动态"},
		Kind:         "workspace",
		Workspace:    "home",
		Selector:     `[data-ui-target="view.home"]`,
	},
	{
		ID:           "view.myboard",
		LabelEN:      "My Board",
		LabelZH:      "我的看板",
		BreadcrumbEN: "My Board",
		BreadcrumbZH: "我的看板",
		SummaryEN:    "Cross-project personal board showing active lines, reviews and updates across all your projects.",
		SummaryZH:    "跨项目个人看板，集中查看所有项目的工作线、待审阅和最新动态。",
		Keywords:     []string{"myboard", "my board", "cross-project", "global board", "我的看板", "全局看板", "跨项目"},
		Kind:         "tab",
		Tab:          "myboard",
		Selector:     `[data-ui-target="view.myboard"]`,
	},
	{
		ID:           "view.map",
		LabelEN:      "Research Map",
		LabelZH:      "研究图谱",
		BreadcrumbEN: "Map",
		BreadcrumbZH: "图谱",
		SummaryEN:    "Interactive graph, list and Gantt views of all units and links in the current project.",
		SummaryZH:    "当前项目所有节点与关系的交互式图谱、列表与甘特图视图。",
		Keywords:     []string{"map", "graph", "mind", "gantt", "topology", "nodes", "图谱", "地图", "关系图", "拓扑", "甘特图", "节点"},
		Kind:         "workspace",
		Workspace:    "map",
		Selector:     `[data-ui-target="view.map"]`,
	},
	{
		ID:           "view.sessions",
		LabelEN:      "Agent Sessions",
		LabelZH:      "智能体会话",
		BreadcrumbEN: "Execute › Sessions",
		BreadcrumbZH: "执行 › 会话",
		SummaryEN:    "Live and past coding-agent runs, transcripts, questions and remote worker sessions.",
		SummaryZH:    "运行中与历史智能体会话、对话记录、待答复问题与远程工作节点。",
		Keywords:     []string{"sessions", "runs", "agent", "agents", "claude", "codex", "transcript", "会话", "智能体", "运行记录", "远程工作"},
		Kind:         "workspace",
		Workspace:    "execute",
		Detail:       "sessions",
		Selector:     `[data-ui-target="view.sessions"]`,
	},
	{
		ID:           "view.board",
		LabelEN:      "Task Board",
		LabelZH:      "任务看板",
		BreadcrumbEN: "Execute › Board",
		BreadcrumbZH: "执行 › 任务看板",
		SummaryEN:    "Kanban board of tasks grouped by status (open, active, review, blocked, done).",
		SummaryZH:    "按状态分组的项目任务看板（待办、进行中、待审阅、阻塞、已完成）。",
		Keywords:     []string{"board", "tasks", "kanban", "todo", "execute", "任务", "看板", "待办", "执行"},
		Kind:         "workspace",
		Workspace:    "execute",
		Detail:       "board",
		Selector:     `[data-ui-target="view.board"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.gpu",
		LabelEN:      "GPU & Jobs",
		LabelZH:      "GPU 与任务队列",
		BreadcrumbEN: "Execute › GPU",
		BreadcrumbZH: "执行 › GPU",
		SummaryEN:    "Live GPU server availability, queued jobs, logs and dispatch monitoring.",
		SummaryZH:    "实时查看 GPU 服务器状态、算力队列、运行日志与任务派发。",
		Keywords:     []string{"gpu", "jobs", "queue", "compute", "cluster", "显卡", "算力", "队列", "集群"},
		Kind:         "workspace",
		Workspace:    "execute",
		Detail:       "gpu",
		Selector:     `[data-ui-target="view.gpu"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.resources",
		LabelEN:      "Project Resources",
		LabelZH:      "项目资源拓扑",
		BreadcrumbEN: "Execute › Resources",
		BreadcrumbZH: "执行 › 资源",
		SummaryEN:    "Visual topology of project repositories, data folders, machines and connected resources.",
		SummaryZH:    "以可视化方式查看项目的代码仓库、数据目录、主机与关联资源。",
		Keywords:     []string{"resources", "locations", "repo", "machines", "devices", "资源", "仓库", "设备", "目录"},
		Kind:         "workspace",
		Workspace:    "execute",
		Detail:       "resources",
		Selector:     `[data-ui-target="view.resources"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.ideas",
		LabelEN:      "Ideas",
		LabelZH:      "想法",
		BreadcrumbEN: "Research › Ideas",
		BreadcrumbZH: "研究 › 想法",
		SummaryEN:    "Capture, extract and import research ideas from InfoHub or other projects.",
		SummaryZH:    "记录、提取并从 InfoHub 或其他项目导入研究想法。",
		Keywords:     []string{"ideas", "idea", "capture", "extract", "infohub", "想法", "点子", "灵感", "导入"},
		Kind:         "workspace",
		Workspace:    "research",
		Detail:       "idea",
		Selector:     `[data-ui-target="view.ideas"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.topics",
		LabelEN:      "Topics & Storylines",
		LabelZH:      "专题与故事线",
		BreadcrumbEN: "Research › Topics",
		BreadcrumbZH: "研究 › 专题",
		SummaryEN:    "Curated subgraphs, story sections, methods, experiments and work lines.",
		SummaryZH:    "按专题与故事线组织的子图，涵盖方法、实验和工作主线。",
		Keywords:     []string{"topics", "topic", "story", "plan", "method", "experiment", "专题", "话题", "故事线", "规划", "实验"},
		Kind:         "workspace",
		Workspace:    "research",
		Detail:       "topic",
		Selector:     `[data-ui-target="view.topics"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.review",
		LabelEN:      "Review & Decisions",
		LabelZH:      "审阅与决策",
		BreadcrumbEN: "Research › Review",
		BreadcrumbZH: "研究 › 审阅",
		SummaryEN:    "Items waiting for your approval, acceptance, decision or reply, plus review history.",
		SummaryZH:    "集中处理等待你审批、验收、决策或回复的事项，以及历史审阅记录。",
		Keywords:     []string{"review", "approval", "acceptance", "decision", "needs", "inbox", "审阅", "审批", "验收", "决策", "待确认"},
		Kind:         "workspace",
		Workspace:    "research",
		Detail:       "review",
		Selector:     `[data-ui-target="view.review"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.assets",
		LabelEN:      "Output & Assets",
		LabelZH:      "产出与素材",
		BreadcrumbEN: "Output › Assets",
		BreadcrumbZH: "产出 › 素材",
		SummaryEN:    "Generated artifacts, figures, media assets, palette and production versions.",
		SummaryZH:    "项目产出的图表、媒体素材、视觉配色与成品版本。",
		Keywords:     []string{"output", "assets", "production", "artifacts", "media", "figures", "产出", "素材", "成果", "图表"},
		Kind:         "workspace",
		Workspace:    "output",
		Detail:       "assets",
		Selector:     `[data-ui-target="view.assets"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.distribution",
		LabelEN:      "Distribution",
		LabelZH:      "发布与传播",
		BreadcrumbEN: "Output › Distribution",
		BreadcrumbZH: "产出 › 发布",
		SummaryEN:    "Outreach channels, milestones and publishing calendar.",
		SummaryZH:    "管理对外发布渠道、里程碑与传播排期。",
		Keywords:     []string{"distribution", "outreach", "publish", "calendar", "channels", "发布", "传播", "渠道", "排期"},
		Kind:         "workspace",
		Workspace:    "output",
		Detail:       "distribution",
		Selector:     `[data-ui-target="view.distribution"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.editor",
		LabelEN:      "Editor",
		LabelZH:      "编辑器",
		BreadcrumbEN: "Editor",
		BreadcrumbZH: "编辑器",
		SummaryEN:    "Multi-pane workspace editor for project files, nodes, diffs and integrated terminal.",
		SummaryZH:    "多栏工作区编辑器，支持编辑文件与节点、查看变更差异及内置终端。",
		Keywords:     []string{"editor", "files", "terminal", "code", "diff", "markdown", "编辑器", "文件", "终端", "代码"},
		Kind:         "workspace",
		Workspace:    "editor",
		Selector:     `[data-ui-target="view.editor"]`,
		FullModeOnly: true,
	},
	{
		ID:           "view.chat",
		LabelEN:      "Assistant Chat",
		LabelZH:      "内置助手",
		BreadcrumbEN: "Assistant",
		BreadcrumbZH: "助手",
		SummaryEN:    "Full-page AI project assistant chat with tool steps, docs search and UI locator.",
		SummaryZH:    "全屏内置项目助手对话，支持工具调用、产品手册检索与界面一键定位。",
		Keywords:     []string{"chat", "assistant", "ai", "help", "助手", "聊天", "对话", "帮助"},
		Kind:         "workspace",
		Workspace:    "assistant",
		Selector:     `[data-ui-target="view.chat"]`,
	},

	// --- Settings: Common & Personal ---
	{
		ID:            "settings.common",
		LabelEN:       "Common Settings",
		LabelZH:       "常用设置",
		BreadcrumbEN:  "Settings › Common",
		BreadcrumbZH:  "设置 › 常用",
		SummaryEN:     "Quick landing page for the most frequently used ARK Studio settings.",
		SummaryZH:     "常用设置入口，快速访问最常调整的配置项。",
		Keywords:      []string{"settings", "common", "preferences", "config", "设置", "常用设置", "偏好"},
		Kind:          "settings",
		SettingsTab:   "common",
		SettingsScope: "home",
		Selector:      `[data-ui-target="settings.common"]`,
	},
	{
		ID:            "settings.personal.profile",
		LabelEN:       "Profile & Language",
		LabelZH:       "个人资料与语言",
		BreadcrumbEN:  "Settings › Personal › Profile",
		BreadcrumbZH:  "设置 › 个人 › 个人资料",
		SummaryEN:     "Display name, avatar, interface language (English / Chinese) and personal environment.",
		SummaryZH:     "修改显示名称、头像、界面语言（中文 / 英文）和个人环境信息。",
		Keywords:      []string{"profile", "avatar", "language", "english", "chinese", "name", "个人资料", "头像", "语言", "中英文", "昵称"},
		Kind:          "settings",
		SettingsTab:   "profile",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.profile"]`,
	},
	{
		ID:            "settings.personal.account",
		LabelEN:       "Account & Password",
		LabelZH:       "账号与密码",
		BreadcrumbEN:  "Settings › Personal › Profile › Account",
		BreadcrumbZH:  "设置 › 个人 › 个人资料 › 账号",
		SummaryEN:     "Sign-in credentials, password change and account session controls.",
		SummaryZH:     "管理登录凭证、修改密码与当前账号会话。",
		Keywords:      []string{"account", "password", "login", "sign out", "账号", "密码", "修改密码", "登录"},
		Kind:          "settings",
		SettingsTab:   "account",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.account"]`,
	},
	{
		ID:            "settings.personal.appearance",
		LabelEN:       "Appearance & Display",
		LabelZH:       "外观与显示",
		BreadcrumbEN:  "Settings › Personal › Appearance",
		BreadcrumbZH:  "设置 › 个人 › 外观与显示",
		SummaryEN:     "Light/Dark/System theme, high contrast, soft dark mode, font scale and Simple/Full UI mode.",
		SummaryZH:     "切换浅色/深色/跟随系统主题、高对比度、柔和暗色、字体缩放及简单/完整模式。",
		Keywords:      []string{"appearance", "display", "theme", "dark", "light", "font", "scale", "contrast", "外观", "显示", "主题", "深色", "浅色", "字体", "字号", "对比度"},
		Kind:          "settings",
		SettingsTab:   "display",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.appearance"]`,
	},
	{
		ID:            "settings.personal.ui_mode",
		LabelEN:       "Simple / Full UI Mode",
		LabelZH:       "简单模式 / 完整模式",
		BreadcrumbEN:  "Settings › Personal › Appearance › Interface Mode",
		BreadcrumbZH:  "设置 › 个人 › 外观与显示 › 界面模式",
		SummaryEN:     "Switch between Simple Mode (streamlined 3-tab workflow) and Full Mode (all workspaces and advanced settings).",
		SummaryZH:     "在简单模式（精简三栏工作流）与完整模式（全部工作区和高级设置）之间切换。",
		Keywords:      []string{"ui mode", "simple mode", "full mode", "advanced mode", "interface mode", "简单模式", "完整模式", "高级模式", "界面模式", "精简模式"},
		Kind:          "settings",
		SettingsTab:   "display",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.ui_mode"]`,
	},
	{
		ID:            "settings.personal.theme",
		LabelEN:       "UI Theme & Palette",
		LabelZH:       "界面配色主题",
		BreadcrumbEN:  "Settings › Personal › Appearance › Theme",
		BreadcrumbZH:  "设置 › 个人 › 外观与显示 › 界面配色",
		SummaryEN:     "Personal accent color, node type colors and visual palette customization.",
		SummaryZH:     "自定义个人界面主题色、节点类型配色方案。",
		Keywords:      []string{"palette", "colors", "ui theme", "accent", "配色", "颜色", "主题色"},
		Kind:          "settings",
		SettingsTab:   "uiTheme",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.theme"]`,
	},
	{
		ID:            "settings.personal.graphs",
		LabelEN:       "Graph Layout & Physics",
		LabelZH:       "图谱布局与物理参数",
		BreadcrumbEN:  "Settings › Personal › Graphs",
		BreadcrumbZH:  "设置 › 个人 › 图谱",
		SummaryEN:     "Force-directed physics sliders, mind-map layout, arrow heads and display options.",
		SummaryZH:     "调整力导向物理参数、思维导图布局、箭头样式与图谱显示选项。",
		Keywords:      []string{"graphs", "graph", "physics", "arrows", "mind", "layout", "图谱设置", "物理", "箭头", "布局"},
		Kind:          "settings",
		SettingsTab:   "graphs",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.graphs"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.personal.notifications",
		LabelEN:       "Notifications",
		LabelZH:       "通知提醒",
		BreadcrumbEN:  "Settings › Personal › Notifications",
		BreadcrumbZH:  "设置 › 个人 › 通知",
		SummaryEN:     "Configure review alerts, agent question notifications and review feed preferences.",
		SummaryZH:     "配置审阅提醒、智能体提问通知与消息订阅偏好。",
		Keywords:      []string{"notifications", "alerts", "bell", "reviews", "通知", "提醒", "消息提醒"},
		Kind:          "settings",
		SettingsTab:   "notifications",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.notifications"]`,
	},
	{
		ID:            "settings.personal.shortcuts",
		LabelEN:       "Shortcuts & Input",
		LabelZH:       "快捷键与输入",
		BreadcrumbEN:  "Settings › Personal › Input › Shortcuts",
		BreadcrumbZH:  "设置 › 个人 › 输入 › 快捷键",
		SummaryEN:     "View or customize keyboard shortcuts, guided tour and experimental UI flags.",
		SummaryZH:     "查看或自定义键盘快捷键、引导教程与实验性功能开关。",
		Keywords:      []string{"shortcuts", "keyboard", "hotkeys", "input", "guidance", "experimental", "快捷键", "按键", "实验功能"},
		Kind:          "settings",
		SettingsTab:   "shortcuts",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.shortcuts"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.personal.plugins",
		LabelEN:       "View Plugins",
		LabelZH:       "视图插件",
		BreadcrumbEN:  "Settings › Personal › Plugins",
		BreadcrumbZH:  "设置 › 个人 › 插件",
		SummaryEN:     "Install, enable or manage ARK Studio view plugins.",
		SummaryZH:     "安装、启用和管理 ARK Studio 视图插件。",
		Keywords:      []string{"plugins", "plugin", "extensions", "插件", "扩展", "视图插件"},
		Kind:          "settings",
		SettingsTab:   "plugins",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.plugins"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.personal.projects",
		LabelEN:       "My Projects",
		LabelZH:       "我的项目",
		BreadcrumbEN:  "Settings › Personal › Projects",
		BreadcrumbZH:  "设置 › 个人 › 我的项目",
		SummaryEN:     "View, switch, create or manage all projects accessible to your account.",
		SummaryZH:     "查看、切换、创建或管理你有权限访问的全部项目。",
		Keywords:      []string{"projects", "my projects", "switch project", "我的项目", "项目列表", "切换项目"},
		Kind:          "settings",
		SettingsTab:   "projects",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.projects"]`,
	},
	{
		ID:            "settings.personal.tokens",
		LabelEN:       "Personal Agent Tokens",
		LabelZH:       "个人智能体令牌",
		BreadcrumbEN:  "Settings › Personal › Agent Access",
		BreadcrumbZH:  "设置 › 个人 › 智能体访问令牌",
		SummaryEN:     "Create and revoke personal API tokens for external coding agents (Claude Code, Codex, DSH).",
		SummaryZH:     "创建和撤销用于外部编程智能体（Claude Code、Codex、DSH）接入的个人 API 令牌。",
		Keywords:      []string{"tokens", "token", "agent access", "api key", "bearer", "pat", "令牌", "密钥", "智能体令牌", "接入凭证"},
		Kind:          "settings",
		SettingsTab:   "agentAccess",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.tokens"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.personal.mobile",
		LabelEN:       "Mobile & Pairing",
		LabelZH:       "手机配对与移动端",
		BreadcrumbEN:  "Settings › Personal › Mobile",
		BreadcrumbZH:  "设置 › 个人 › 手机配对",
		SummaryEN:     "Generate QR code / pairing code to connect your phone, manage paired devices and quick phone tunnel.",
		SummaryZH:     "生成二维码或配对码连接手机端、管理已配对设备以及本地一键手机隧道。",
		Keywords:      []string{"mobile", "phone", "pair", "pairing", "qr", "qrcode", "android", "ios", "手机", "配对", "二维码", "扫码", "移动端", "手机端"},
		Kind:          "settings",
		SettingsTab:   "mobile",
		SettingsScope: "personal",
		Selector:      `[data-ui-target="settings.personal.mobile"]`,
	},

	// --- Settings: Project ---
	{
		ID:            "settings.project.setup",
		LabelEN:       "Project Setup & Resources",
		LabelZH:       "项目环境与资源配置",
		BreadcrumbEN:  "Settings › Project › Setup & Resources",
		BreadcrumbZH:  "设置 › 项目 › 环境与资源",
		SummaryEN:     "Configure project repositories, working directories, compute hosts, commands and setup confirmation.",
		SummaryZH:     "配置项目代码仓库、本地/远程目录、计算主机、运行命令与环境确认状态。",
		Keywords:      []string{"setup", "resources", "locations", "repository", "paths", "workspace", "项目配置", "环境", "资源配置", "仓库路径", "目录"},
		Kind:          "settings",
		SettingsTab:   "setupResources",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.setup"]`,
	},
	{
		ID:            "settings.personal.assistant",
		LabelEN:       "Personal Assistant API",
		LabelZH:       "个人助手 API 配置",
		BreadcrumbEN:  "Settings › Project › Agents › Just me › Assistant API",
		BreadcrumbZH:  "设置 › 项目 › 智能体 › 仅我生效 › 助手 API",
		SummaryEN:     "Set your own OpenAI-compatible / DeepSeek API key, base URL and model for the built-in Assistant.",
		SummaryZH:     "配置内置助手使用的个人 DeepSeek / OpenAI 兼容 API Key、接口地址和模型。",
		Keywords:      []string{"assistant", "api key", "deepseek", "model", "llm", "personal assistant", "助手", "助手配置", "api密钥", "模型配置", "deepseek key"},
		Kind:          "settings",
		SettingsTab:   "assistant",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.personal.assistant"]`,
	},
	{
		ID:            "settings.project.agents",
		LabelEN:       "Project Agents & Rules",
		LabelZH:       "项目智能体与规则",
		BreadcrumbEN:  "Settings › Project › Agents",
		BreadcrumbZH:  "设置 › 项目 › 智能体",
		SummaryEN:     "Project-shared agent presets, model accounts, agent rules, skills, worktrees and project assistant.",
		SummaryZH:     "配置项目共享的智能体预设、模型账号、协作规则、技能、worktrees 与项目助手。",
		Keywords:      []string{"project agents", "agent rules", "skills", "worktrees", "model accounts", "项目智能体", "智能体规则", "技能", "模型账号"},
		Kind:          "settings",
		SettingsTab:   "agents",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.agents"]`,
	},
	{
		ID:            "settings.project.members",
		LabelEN:       "Project Members & Access",
		LabelZH:       "项目成员与权限",
		BreadcrumbEN:  "Settings › Project › Members",
		BreadcrumbZH:  "设置 › 项目 › 成员",
		SummaryEN:     "Add or remove project collaborators and set read, write or admin permissions.",
		SummaryZH:     "添加或移除项目协作成员，设置只读、可写或管理员权限。",
		Keywords:      []string{"members", "collaborators", "permissions", "share", "access", "成员", "协作者", "项目权限", "共享"},
		Kind:          "settings",
		SettingsTab:   "members",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.members"]`,
	},
	{
		ID:            "settings.project.lines",
		LabelEN:       "Work Lines & Markers",
		LabelZH:       "工作线与标记",
		BreadcrumbEN:  "Settings › Project › Lines & Markers",
		BreadcrumbZH:  "设置 › 项目 › 工作线与标记",
		SummaryEN:     "Manage project research lines (branches) and custom node markers.",
		SummaryZH:     "管理项目研究工作线（分支）与自定义节点标记。",
		Keywords:      []string{"lines", "branches", "markers", "tags", "工作线", "分支", "标记"},
		Kind:          "settings",
		SettingsTab:   "lines",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.lines"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.project.schedules",
		LabelEN:       "Scheduled Assistant Tasks",
		LabelZH:       "定时助手任务",
		BreadcrumbEN:  "Settings › Project › Schedules",
		BreadcrumbZH:  "设置 › 项目 › 定时任务",
		SummaryEN:     "Configure recurring automated assistant tasks and dry-run review schedules.",
		SummaryZH:     "配置周期性自动执行的助手任务与定时巡检。",
		Keywords:      []string{"schedules", "cron", "automation", "periodic", "定时任务", "自动巡检", "计划任务"},
		Kind:          "settings",
		SettingsTab:   "schedules",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.schedules"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.project.data",
		LabelEN:       "Export, Backup & Archive",
		LabelZH:       "导出、备份与归档",
		BreadcrumbEN:  "Settings › Project › Data",
		BreadcrumbZH:  "设置 › 项目 › 数据与导出",
		SummaryEN:     "Export project archive/Markdown bundle, manage session uploads, archive or delete the project.",
		SummaryZH:     "导出项目归档包或 Markdown 文档包、管理会话上传、归档或删除项目。",
		Keywords:      []string{"data", "export", "backup", "archive", "delete project", "markdown bundle", "导出", "备份", "归档", "删除项目", "数据"},
		Kind:          "settings",
		SettingsTab:   "data",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.data"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.project.trash",
		LabelEN:       "Project Trash",
		LabelZH:       "项目回收站",
		BreadcrumbEN:  "Settings › Project › Trash",
		BreadcrumbZH:  "设置 › 项目 › 回收站",
		SummaryEN:     "Inspect and restore recently deleted units in the current project.",
		SummaryZH:     "查看并恢复当前项目中最近删除的节点。",
		Keywords:      []string{"trash", "restore", "deleted", "bin", "回收站", "恢复", "已删除"},
		Kind:          "settings",
		SettingsTab:   "trash",
		SettingsScope: "project",
		Selector:      `[data-ui-target="settings.project.trash"]`,
		FullModeOnly:  true,
	},

	// --- Settings: Admin (Organization & Server) ---
	{
		ID:            "settings.admin.accounts",
		LabelEN:       "Users & Invites",
		LabelZH:       "用户与邀请管理",
		BreadcrumbEN:  "Settings › Admin › Accounts",
		BreadcrumbZH:  "设置 › 管理 › 用户与邀请",
		SummaryEN:     "Create organization accounts, assign roles and manage invite sign-up links.",
		SummaryZH:     "创建组织账号、分配角色以及管理成员邀请注册链接。",
		Keywords:      []string{"admin", "users", "accounts", "invites", "signup", "org", "用户管理", "邀请", "组织", "管理员", "账号管理"},
		Kind:          "settings",
		SettingsTab:   "admin",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.accounts"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.storage",
		LabelEN:       "Server Storage & All Projects",
		LabelZH:       "存储与全部项目",
		BreadcrumbEN:  "Settings › Admin › Storage",
		BreadcrumbZH:  "设置 › 管理 › 存储",
		SummaryEN:     "Configure project storage root, move projects and inspect all projects on the server.",
		SummaryZH:     "配置服务器项目存储路径、迁移目录并查看服务器上的全部项目。",
		Keywords:      []string{"storage", "disk", "all projects", "move project", "存储", "磁盘", "全部项目", "路径迁移"},
		Kind:          "settings",
		SettingsTab:   "storage",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.storage"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.health",
		LabelEN:       "Server Status & Global Assistant",
		LabelZH:       "服务器状态与全局助手",
		BreadcrumbEN:  "Settings › Admin › Server Status",
		BreadcrumbZH:  "设置 › 管理 › 服务器状态",
		SummaryEN:     "Dependency health checks, read-only server environment values and server-wide default Assistant config.",
		SummaryZH:     "查看服务器依赖健康检查、环境变量和服务器级默认助手配置。",
		Keywords:      []string{"health", "server status", "server env", "global assistant", "diagnostics", "服务器状态", "健康检查", "全局助手", "诊断"},
		Kind:          "settings",
		SettingsTab:   "health",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.health"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.providers",
		LabelEN:       "Agent Providers",
		LabelZH:       "智能体提供商",
		BreadcrumbEN:  "Settings › Admin › Providers",
		BreadcrumbZH:  "设置 › 管理 › 智能体提供商",
		SummaryEN:     "Inspect installed coding-agent CLIs on the server and configure shared model provider accounts.",
		SummaryZH:     "检查服务器上已安装的编程智能体 CLI，配置共享模型提供商账号。",
		Keywords:      []string{"providers", "cli", "claude", "codex", "gemini", "model provider", "提供商", "模型提供商", "cli工具"},
		Kind:          "settings",
		SettingsTab:   "providers",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.providers"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.gpu",
		LabelEN:       "GPU Servers Configuration",
		LabelZH:       "GPU 服务器配置",
		BreadcrumbEN:  "Settings › Admin › GPU",
		BreadcrumbZH:  "设置 › 管理 › GPU 服务器",
		SummaryEN:     "Add, probe and manage SSH GPU servers and compute cluster configuration.",
		SummaryZH:     "添加、探测并管理 SSH GPU 服务器与算力集群配置。",
		Keywords:      []string{"gpu servers", "ssh", "cluster", "compute", "gpu配置", "显卡服务器", "算力配置"},
		Kind:          "settings",
		SettingsTab:   "gpu",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.gpu"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.remote_access",
		LabelEN:       "Remote Access",
		LabelZH:       "远程访问",
		BreadcrumbEN:  "Settings › Admin › Remote Access",
		BreadcrumbZH:  "设置 › 管理 › 远程访问",
		SummaryEN:     "Enable multi-user sign-in and expose a personal ARK instance safely over the internet.",
		SummaryZH:     "为个人版 ARK 开启账号登录并安全开放外网远程访问。",
		Keywords:      []string{"remote access", "internet", "public", "lan", "远程访问", "外网访问", "公网"},
		Kind:          "settings",
		SettingsTab:   "remoteAccess",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.remote_access"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},
	{
		ID:            "settings.admin.tunnel",
		LabelEN:       "Cloudflare Tunnel",
		LabelZH:       "Cloudflare 隧道",
		BreadcrumbEN:  "Settings › Admin › Tunnel",
		BreadcrumbZH:  "设置 › 管理 › 隧道",
		SummaryEN:     "Configure and monitor Cloudflare Tunnel for HTTPS access from phones and remote browsers.",
		SummaryZH:     "配置和监控 Cloudflare 隧道，为手机与远程浏览器提供 HTTPS 访问。",
		Keywords:      []string{"tunnel", "cloudflare", "cloudflared", "https", "隧道", "内网穿透", "公网隧道"},
		Kind:          "settings",
		SettingsTab:   "tunnel",
		SettingsScope: "admin",
		Selector:      `[data-ui-target="settings.admin.tunnel"]`,
		FullModeOnly:  true,
		RequiresAdmin: true,
	},

	// --- Settings: Device & About ---
	{
		ID:            "settings.device.app",
		LabelEN:       "Desktop App Settings",
		LabelZH:       "桌面应用设置",
		BreadcrumbEN:  "Settings › This Device › App",
		BreadcrumbZH:  "设置 › 本机 › 桌面应用",
		SummaryEN:     "Desktop app server connection, local hub, auto-updates and native window preferences.",
		SummaryZH:     "管理桌面端服务器连接、本地中心、自动更新与窗口偏好。",
		Keywords:      []string{"desktop", "app", "updates", "hub", "electron", "tauri", "桌面应用", "桌面端", "客户端", "更新"},
		Kind:          "settings",
		SettingsTab:   "app",
		SettingsScope: "device",
		Selector:      `[data-ui-target="settings.device.app"]`,
	},
	{
		ID:            "settings.device.browser",
		LabelEN:       "Browser & Offline Cache",
		LabelZH:       "浏览器与离线缓存",
		BreadcrumbEN:  "Settings › This Device › Browser",
		BreadcrumbZH:  "设置 › 本机 › 浏览器与缓存",
		SummaryEN:     "Browser push permission, local IndexedDB offline cache management and standby server.",
		SummaryZH:     "管理浏览器通知权限、本地离线缓存清理与备用服务器设置。",
		Keywords:      []string{"browser", "cache", "offline", "standby", "permission", "浏览器", "缓存", "离线缓存", "清理缓存"},
		Kind:          "settings",
		SettingsTab:   "browser",
		SettingsScope: "device",
		Selector:      `[data-ui-target="settings.device.browser"]`,
		FullModeOnly:  true,
	},
	{
		ID:            "settings.about",
		LabelEN:       "About ARK Studio",
		LabelZH:       "关于 ARK Studio",
		BreadcrumbEN:  "Settings › About",
		BreadcrumbZH:  "设置 › 关于",
		SummaryEN:     "Version info, release updates, build details and documentation links.",
		SummaryZH:     "查看版本号、检查更新、构建信息与产品说明。",
		Keywords:      []string{"about", "version", "update", "changelog", "release", "关于", "版本", "检查更新", "升级"},
		Kind:          "settings",
		SettingsTab:   "about",
		SettingsScope: "about",
		Selector:      `[data-ui-target="settings.about"]`,
	},
}

var uiTargetByID = func() map[string]UITarget {
	m := make(map[string]UITarget, len(UITargets))
	for _, t := range UITargets {
		m[t.ID] = t
	}
	return m
}()

// LookupUITarget returns a whitelisted UITarget by exact ID.
func LookupUITarget(id string) (UITarget, bool) {
	t, ok := uiTargetByID[strings.TrimSpace(id)]
	return t, ok
}

func uiTargetSummaryObj(t UITarget) *pyjson.Object {
	return pyjson.NewObject(
		"id", t.ID,
		"label_en", t.LabelEN,
		"label_zh", t.LabelZH,
		"breadcrumb_en", t.BreadcrumbEN,
		"breadcrumb_zh", t.BreadcrumbZH,
		"summary_en", t.SummaryEN,
		"summary_zh", t.SummaryZH,
		"kind", t.Kind,
		"full_mode_only", t.FullModeOnly,
		"requires_admin", t.RequiresAdmin,
	)
}

func uiActionObj(t UITarget, reason string) *pyjson.Object {
	o := pyjson.NewObject(
		"target_id", t.ID,
		"label_en", t.LabelEN,
		"label_zh", t.LabelZH,
		"breadcrumb_en", t.BreadcrumbEN,
		"breadcrumb_zh", t.BreadcrumbZH,
		"kind", t.Kind,
		"workspace", t.Workspace,
		"detail", t.Detail,
		"tab", t.Tab,
		"settings_tab", t.SettingsTab,
		"settings_scope", t.SettingsScope,
		"selector", t.Selector,
		"full_mode_only", t.FullModeOnly,
		"requires_admin", t.RequiresAdmin,
	)
	if reason != "" {
		o.Set("reason", reason)
	}
	return o
}

func scoreUITarget(t UITarget, lowerQuery string, direct, expanded []string) int {
	score := 0
	idL := strings.ToLower(t.ID)
	enL := strings.ToLower(t.LabelEN + " " + t.BreadcrumbEN)
	zhL := strings.ToLower(t.LabelZH + " " + t.BreadcrumbZH)
	sumL := strings.ToLower(t.SummaryEN + " " + t.SummaryZH)
	kwJoined := strings.ToLower(strings.Join(t.Keywords, " "))

	if idL == lowerQuery {
		return 1000
	}
	if len(lowerQuery) >= 2 {
		if strings.Contains(idL, lowerQuery) {
			score += 50
		}
		if strings.Contains(enL, lowerQuery) || strings.Contains(zhL, lowerQuery) {
			score += 45
		}
		if strings.Contains(kwJoined, lowerQuery) {
			score += 35
		}
		if strings.Contains(sumL, lowerQuery) {
			score += 20
		}
	}

	for _, kw := range t.Keywords {
		kwL := strings.ToLower(kw)
		if kwL == lowerQuery {
			score += 40
		} else if len(kwL) >= 2 && strings.Contains(lowerQuery, kwL) {
			score += 24
		}
	}

	for _, tok := range direct {
		if strings.Contains(idL, tok) {
			score += 18
		}
		if strings.Contains(enL, tok) || strings.Contains(zhL, tok) {
			score += 16
		}
		if strings.Contains(kwJoined, tok) {
			score += 14
		}
		if strings.Contains(sumL, tok) {
			score += 8
		}
	}
	for _, tok := range expanded {
		if strings.Contains(idL, tok) {
			score += 10
		}
		if strings.Contains(enL, tok) || strings.Contains(zhL, tok) {
			score += 9
		}
		if strings.Contains(kwJoined, tok) {
			score += 8
		}
		if strings.Contains(sumL, tok) {
			score += 4
		}
	}
	return score
}

func (e *Env) searchUITargets(args *pyjson.Object) (*pyjson.Object, error) {
	query := pytext.Strip(orEmpty(args.Value("query")))
	if query == "" {
		views := []any{}
		personal := []any{}
		project := []any{}
		admin := []any{}
		device := []any{}
		for _, t := range UITargets {
			item := pyjson.NewObject(
				"id", t.ID,
				"label_en", t.LabelEN,
				"label_zh", t.LabelZH,
				"breadcrumb_en", t.BreadcrumbEN,
				"breadcrumb_zh", t.BreadcrumbZH,
				"full_mode_only", t.FullModeOnly,
				"requires_admin", t.RequiresAdmin,
			)
			switch {
			case t.Kind != "settings":
				views = append(views, item)
			case t.SettingsScope == "personal" || t.SettingsScope == "home":
				personal = append(personal, item)
			case t.SettingsScope == "project":
				project = append(project, item)
			case t.SettingsScope == "admin":
				admin = append(admin, item)
			default:
				device = append(device, item)
			}
		}
		return pyjson.NewObject(
			"total", int64(len(UITargets)),
			"groups", pyjson.NewObject(
				"views", views,
				"settings_personal", personal,
				"settings_project", project,
				"settings_admin", admin,
				"settings_device_and_about", device,
			),
		), nil
	}

	limit, err := intArg(args.Value("limit"), 8)
	if err != nil {
		return nil, err
	}
	limit = clampInt(limit, 1, 20)

	lower := strings.ToLower(query)
	direct, expanded := extractQueryTerms(query)

	type scored struct {
		target UITarget
		score  int
	}
	var matches []scored
	for _, t := range UITargets {
		if s := scoreUITarget(t, lower, direct, expanded); s > 0 {
			matches = append(matches, scored{target: t, score: s})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].target.ID < matches[j].target.ID
	})
	total := len(matches)
	if len(matches) > int(limit) {
		matches = matches[:limit]
	}
	out := make([]any, 0, len(matches))
	for _, m := range matches {
		out = append(out, uiTargetSummaryObj(m.target))
	}
	return pyjson.NewObject("query", query, "total", int64(total), "targets", out), nil
}

func (e *Env) locateUI(args *pyjson.Object) (*pyjson.Object, error) {
	targetID := pytext.Strip(orEmpty(args.Value("target_id")))
	if targetID == "" {
		return nil, valueErr("target_id is required")
	}
	target, ok := LookupUITarget(targetID)
	if !ok {
		// Suggest closest valid target IDs so the model can self-correct.
		lower := strings.ToLower(targetID)
		direct, expanded := extractQueryTerms(targetID)
		type cand struct {
			id    string
			score int
		}
		var cands []cand
		for _, t := range UITargets {
			if s := scoreUITarget(t, lower, direct, expanded); s > 0 {
				cands = append(cands, cand{id: t.ID, score: s})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			return cands[i].id < cands[j].id
		})
		var sug []string
		for i := 0; i < len(cands) && i < 5; i++ {
			sug = append(sug, cands[i].id)
		}
		msg := "Unknown UI target_id: " + targetID + ". Use search_ui_targets to find valid whitelisted target IDs."
		if len(sug) > 0 {
			msg += " Closest matches: " + strings.Join(sug, ", ")
		}
		return pyjson.NewObject("error", msg), nil
	}
	reason := pytext.Strip(orEmpty(args.Value("reason")))
	reason, _ = truncateRunes(reason, 200)
	action := uiActionObj(target, reason)
	return pyjson.NewObject("ok", true, "ui_action", action), nil
}
