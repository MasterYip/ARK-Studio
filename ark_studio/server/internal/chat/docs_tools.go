// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"arkstudio/go/internal/agentdocs"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

type docAliasRule struct {
	triggers []string
	expands  []string
}

// bilingualDocAliases maps common Chinese (and bilingual) ARK product terms to
// the English terms used across the embedded docs/ Markdown corpus.
var bilingualDocAliases = []docAliasRule{
	{
		triggers: []string{"手机", "配对", "二维码", "移动端", "扫码", "安卓", "iphone", "android", "ios", "移动端配对", "phone", "qr"},
		expands:  []string{"mobile", "pair", "pairing", "qr", "phone", "tunnel", "pwa"},
	},
	{
		triggers: []string{"外观", "主题", "深色", "浅色", "暗黑", "字体", "字号", "语言", "简单模式", "完整模式", "高级模式", "配色", "颜色", "对比度", "界面模式"},
		expands:  []string{"appearance", "theme", "dark", "light", "font", "language", "simple", "full", "mode", "palette", "contrast"},
	},
	{
		triggers: []string{"设置", "配置", "环境", "资源", "路径", "仓库", "目录", "工作区", "初始化", "项目设置"},
		expands:  []string{"setup", "resource", "resources", "location", "config", "repository", "workspace", "settings"},
	},
	{
		triggers: []string{"审批", "验收", "审阅", "评审", "待确认", "需要你", "决策"},
		expands:  []string{"review", "approval", "acceptance", "needs", "decision"},
	},
	{
		triggers: []string{"智能体", "会话", "令牌", "密钥", "代理", "模型", "提供商", "接入", "外部智能体"},
		expands:  []string{"agent", "agents", "session", "token", "tokens", "provider", "providers", "model", "interface", "external"},
	},
	{
		triggers: []string{"图谱", "地图", "拓扑", "关系图", "关系图谱", "思维导图", "脑图", "力导向", "布局", "箭头"},
		expands:  []string{"graph", "map", "mind", "layout", "force", "arrow"},
	},
	{
		triggers: []string{"快捷键", "命令面板", "工作台", "分屏", "侧边栏"},
		expands:  []string{"shortcut", "shortcuts", "palette", "workbench", "split", "panel"},
	},
	{
		triggers: []string{"插件", "扩展", "视图插件"},
		expands:  []string{"plugin", "plugins", "extension"},
	},
	{
		triggers: []string{"导出", "备份", "归档", "迁移", "导入", "打包", "markdown"},
		expands:  []string{"export", "backup", "archive", "import", "bundle", "markdown"},
	},
	{
		triggers: []string{"安装", "桌面", "桌面端", "桌面应用", "更新", "升级", "部署", "运维", "服务器", "跨平台"},
		expands:  []string{"install", "desktop", "update", "server", "operations", "cross-platform"},
	},
	{
		triggers: []string{"账号", "账户", "用户", "权限", "成员", "邀请", "登录", "团队", "组织", "多用户", "管理员"},
		expands:  []string{"account", "accounts", "user", "access", "member", "invite", "login", "multi-user", "admin"},
	},
	{
		triggers: []string{"显卡", "算力", "队列", "任务", "派发", "集群"},
		expands:  []string{"gpu", "queue", "job", "jobs", "dispatch", "task"},
	},
	{
		triggers: []string{"隧道", "公网", "外网", "远程", "远程访问", "cloudflare"},
		expands:  []string{"tunnel", "remote", "cloudflare", "public"},
	},
	{
		triggers: []string{"专题", "话题", "故事线", "主线", "工作线"},
		expands:  []string{"topic", "topics", "story", "line"},
	},
	{
		triggers: []string{"历史", "版本", "恢复", "回滚", "差异", "变更记录"},
		expands:  []string{"history", "diff", "restore", "git"},
	},
	{
		triggers: []string{"收件箱", "通知", "消息", "提醒"},
		expands:  []string{"inbox", "notification", "messaging", "message"},
	},
	{
		triggers: []string{"首页", "主页", "总览", "看板", "我的看板", "引导"},
		expands:  []string{"home", "overview", "board", "starter"},
	},
	{
		triggers: []string{"待机", "离线", "缓存", "同步", "热备"},
		expands:  []string{"standby", "offline", "cache", "sync"},
	},
	{
		triggers: []string{"技能", "提示词", "工作模式"},
		expands:  []string{"skill", "skills", "prompt", "working-mode"},
	},
	{
		triggers: []string{"助手", "聊天", "对话", "api", "deepseek", "dsh"},
		expands:  []string{"assistant", "chat", "dsh", "deepseek"},
	},
}

// extractQueryTerms parses a query into direct tokens and bilingual expanded terms.
func extractQueryTerms(query string) (direct []string, expanded []string) {
	lower := strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return nil, nil
	}
	directSeen := map[string]bool{}
	addDirect := func(tok string) {
		tok = strings.TrimSpace(tok)
		if tok == "" || directSeen[tok] {
			return
		}
		if utf8.RuneCountInString(tok) == 1 && !unicode.Is(unicode.Han, []rune(tok)[0]) {
			return
		}
		directSeen[tok] = true
		direct = append(direct, tok)
	}
	// Split into ASCII alphanumeric/hyphen runs and contiguous Han runs.
	var asciiBuf, hanBuf strings.Builder
	flushASCII := func() {
		if asciiBuf.Len() > 0 {
			addDirect(asciiBuf.String())
			asciiBuf.Reset()
		}
	}
	flushHan := func() {
		if hanBuf.Len() > 0 {
			addDirect(hanBuf.String())
			hanBuf.Reset()
		}
	}
	for _, r := range lower {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			hanBuf.WriteRune(r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			flushHan()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushHan()
		}
	}
	flushASCII()
	flushHan()

	expSeen := map[string]bool{}
	for _, rule := range bilingualDocAliases {
		matched := false
		for _, trig := range rule.triggers {
			if strings.Contains(lower, trig) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		for _, ex := range rule.expands {
			if !directSeen[ex] && !expSeen[ex] {
				expSeen[ex] = true
				expanded = append(expanded, ex)
			}
		}
	}
	return direct, expanded
}

func headingLineNumbers(md string, headings []agentdocs.Heading) []int {
	if len(headings) == 0 {
		return nil
	}
	lines := strings.Split(md, "\n")
	out := make([]int, len(headings))
	for i := range out {
		out[i] = -1
	}
	pos := 0
	inFence := false
	fence := ""
	for i, line := range lines {
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) <= 3 {
			for _, m := range []string{"```", "~~~"} {
				if strings.HasPrefix(t, m) {
					if !inFence {
						inFence, fence = true, m
					} else if fence == m {
						inFence, fence = false, ""
					}
				}
			}
		}
		if inFence || pos >= len(headings) {
			continue
		}
		if len(line)-len(t) > 3 {
			continue
		}
		if !strings.HasPrefix(t, "#") {
			continue
		}
		h := headings[pos]
		prefix := strings.Repeat("#", h.Level) + " "
		if strings.HasPrefix(t, prefix) || strings.HasPrefix(t, strings.Repeat("#", h.Level)+"\t") {
			out[pos] = i
			pos++
		}
	}
	return out
}

func enclosingHeading(lineIdx int, headings []agentdocs.Heading, hLines []int) (text, slug string) {
	for i := len(headings) - 1; i >= 0; i-- {
		if hLines[i] >= 0 && hLines[i] <= lineIdx {
			return headings[i].Text, headings[i].Slug
		}
	}
	if len(headings) > 0 {
		return headings[0].Text, headings[0].Slug
	}
	return "", ""
}

func truncateRunes(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s, false
	}
	r := []rune(s)
	cut := string(r[:maxRunes])
	return cut, true
}

func cleanSnippet(line string, maxRunes int) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(line)), " ")
	if out, truncated := truncateRunes(s, maxRunes); truncated {
		return strings.TrimRight(out, " ,;:") + "..."
	}
	return s
}

type docHit struct {
	doc     *agentdocs.Doc
	score   int
	heading string
	slug    string
	snippet string
}

func (e *Env) searchArkDocs(args *pyjson.Object) (*pyjson.Object, error) {
	if e.Docs == nil {
		return pyjson.NewObject("error", "Product documentation is not loaded in this environment."), nil
	}
	query := pytext.Strip(orEmpty(args.Value("query")))
	if query == "" {
		return nil, valueErr("query is required")
	}
	section := strings.ToLower(pytext.Strip(orEmpty(args.Value("section"))))
	limit, err := intArg(args.Value("limit"), 6)
	if err != nil {
		return nil, err
	}
	limit = clampInt(limit, 1, 12)

	direct, expanded := extractQueryTerms(query)
	lowerQuery := strings.ToLower(query)

	var hits []docHit
	for _, doc := range e.Docs.Docs {
		if section != "" && doc.Section != section {
			continue
		}
		score := 0
		titleL := strings.ToLower(doc.Title)
		pathL := strings.ToLower(doc.Path)
		summaryL := strings.ToLower(doc.Summary)

		if len(lowerQuery) >= 2 {
			if strings.Contains(titleL, lowerQuery) {
				score += 40
			}
			if strings.Contains(pathL, lowerQuery) {
				score += 30
			}
			if strings.Contains(summaryL, lowerQuery) {
				score += 20
			}
		}

		for _, tok := range direct {
			if strings.Contains(titleL, tok) {
				score += 16
			}
			if strings.Contains(pathL, tok) {
				score += 14
			}
			if strings.Contains(summaryL, tok) {
				score += 10
			}
		}
		for _, tok := range expanded {
			if strings.Contains(titleL, tok) {
				score += 9
			}
			if strings.Contains(pathL, tok) {
				score += 8
			}
			if strings.Contains(summaryL, tok) {
				score += 5
			}
		}

		headings := agentdocs.Headings(doc.Text)
		hLines := headingLineNumbers(doc.Text, headings)
		bestHeadingScore := 0
		bestHeadingText := ""
		bestHeadingSlug := ""
		for _, h := range headings {
			hl := strings.ToLower(h.Text)
			hs := 0
			if len(lowerQuery) >= 2 && strings.Contains(hl, lowerQuery) {
				hs += 25
			}
			for _, tok := range direct {
				if strings.Contains(hl, tok) {
					hs += 10
				}
			}
			for _, tok := range expanded {
				if strings.Contains(hl, tok) {
					hs += 5
				}
			}
			if hs > 0 {
				score += hs
				if hs > bestHeadingScore {
					bestHeadingScore = hs
					bestHeadingText = h.Text
					bestHeadingSlug = h.Slug
				}
			}
		}

		lines := strings.Split(doc.Text, "\n")
		bestLineScore := 0
		bestLineIdx := -1
		bodyBonus := 0
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") {
				continue
			}
			ll := strings.ToLower(t)
			ls := 0
			if len(lowerQuery) >= 2 && strings.Contains(ll, lowerQuery) {
				ls += 12
			}
			for _, tok := range direct {
				if strings.Contains(ll, tok) {
					ls += 4
				}
			}
			for _, tok := range expanded {
				if strings.Contains(ll, tok) {
					ls += 2
				}
			}
			if ls > 0 {
				if bodyBonus < 24 {
					bodyBonus += min(ls, 6)
				}
				if ls > bestLineScore {
					bestLineScore = ls
					bestLineIdx = i
				}
			}
		}
		score += bodyBonus
		if score <= 0 {
			continue
		}

		snippet := cleanSnippet(doc.Summary, 220)
		headingText, headingSlug := bestHeadingText, bestHeadingSlug
		if bestLineIdx >= 0 {
			snippet = cleanSnippet(lines[bestLineIdx], 220)
			if headingSlug == "" || bestLineScore >= bestHeadingScore {
				headingText, headingSlug = enclosingHeading(bestLineIdx, headings, hLines)
			}
		}
		hits = append(hits, docHit{
			doc:     doc,
			score:   score,
			heading: headingText,
			slug:    headingSlug,
			snippet: snippet,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].doc.Path < hits[j].doc.Path
	})

	total := len(hits)
	if len(hits) > int(limit) {
		hits = hits[:limit]
	}
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, pyjson.NewObject(
			"path", h.doc.Path,
			"title", h.doc.Title,
			"section", h.doc.Section,
			"heading", h.heading,
			"slug", h.slug,
			"snippet", h.snippet,
		))
	}
	return pyjson.NewObject("query", query, "total", int64(total), "hits", out), nil
}

func (e *Env) readArkDoc(args *pyjson.Object) (*pyjson.Object, error) {
	if e.Docs == nil {
		return pyjson.NewObject("error", "Product documentation is not loaded in this environment."), nil
	}
	rawPath := pytext.Strip(orEmpty(args.Value("path")))
	if rawPath == "" {
		return nil, valueErr("path is required")
	}
	doc, ok := e.Docs.Get(rawPath)
	if !ok {
		return pyjson.NewObject("error", "Unknown doc path: "+rawPath+". Use search_ark_docs to find valid documentation paths."), nil
	}
	maxChars, err := intArg(args.Value("max_chars"), 4000)
	if err != nil {
		return nil, err
	}
	maxChars = clampInt(maxChars, 200, 10000)

	section := pytext.Strip(orEmpty(args.Value("section")))
	text := doc.Text
	resolvedSection := ""
	headings := agentdocs.Headings(doc.Text)
	if section != "" {
		if sec, found := agentdocs.Section(doc.Text, section); found {
			text = sec
			resolvedSection = section
		} else if slug := agentdocs.Slug(section); slug != "" {
			if sec, found := agentdocs.Section(doc.Text, slug); found {
				text = sec
				resolvedSection = slug
			} else {
				var slugs []string
				for _, h := range headings {
					if len(slugs) >= 20 {
						break
					}
					slugs = append(slugs, h.Slug)
				}
				return pyjson.NewObject("error", "Unknown section "+section+" in "+doc.Path+". Available slugs: "+strings.Join(slugs, ", ")), nil
			}
		} else {
			return pyjson.NewObject("error", "Unknown section "+section+" in "+doc.Path), nil
		}
	}

	totalChars := utf8.RuneCountInString(text)
	content, truncated := truncateRunes(text, int(maxChars))
	if truncated {
		content += "\n\n... [truncated; pass section='<slug>' to read a specific section]"
	}
	headingList := make([]any, 0, min(len(headings), 25))
	for i, h := range headings {
		if i >= 25 {
			break
		}
		headingList = append(headingList, pyjson.NewObject("level", int64(h.Level), "text", h.Text, "slug", h.Slug))
	}
	return pyjson.NewObject(
		"path", doc.Path,
		"title", doc.Title,
		"section", resolvedSection,
		"truncated", truncated,
		"total_chars", int64(totalChars),
		"headings", headingList,
		"content", content,
	), nil
}
