// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package schedules

// Template is a built-in starting point; the person edits name, prompt and
// schedule before saving.
type Template struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameEN string `json:"name_en"`
	Prompt string `json:"prompt"`
	Spec   Spec   `json:"schedule"`
	Mode   string `json:"mode"`
}

// Templates are the built-in tasks.
var Templates = []Template{
	{
		ID: "branch-tags", Name: "维护研究线标签", NameEN: "Maintain line tags", Mode: "suggest",
		Spec: Spec{Kind: "daily", At: "07:00", TZOffset: 480},
		Prompt: "维护本项目的研究线标签（branch_status 返回的 prefix，例如 branch:<名称>）。\n" +
			"1. 调用 suggest_line_tags 读取没有研究线标签的节点的建议。\n" +
			"2. 只对 inherit 里的建议动手：用 get_unit 确认节点和它的父节点属于同一条研究线，再用 add_tags 加上建议的标签。拿不准的跳过。\n" +
			"3. new_lines（新研究线）不要直接建：在总结里列出来（根节点、建议的名称、节点数），由人决定。\n" +
			"4. 不删除任何标签。最后总结：加了哪些标签、跳过了哪些、建议的新研究线。",
	},
	{
		ID: "orphans", Name: "整理孤立节点", NameEN: "Tidy orphan nodes", Mode: "suggest",
		Spec: Spec{Kind: "weekly", At: "08:00", Weekday: 1, TZOffset: 480},
		Prompt: "整理没有上级的节点。\n" +
			"1. 调用 orphan_units 列出既没有 part_of 也没有 derived_from 上级的节点（专题除外）。\n" +
			"2. 对每个节点用 get_unit 和 search_units 找最合适的上级（任务、问题或专题），有把握时用 link_units 建 part_of 关联。\n" +
			"3. 找不到合适上级的不要硬连，在总结里列出来。\n" +
			"4. 不删除、不归档任何节点。最后总结：连了哪些、哪些留给人处理。",
	},
	{
		ID: "stalled-lines", Name: "停滞研究线提醒", NameEN: "Stalled lines summary", Mode: "apply",
		Spec: Spec{Kind: "daily", At: "09:00", TZOffset: 480},
		Prompt: "汇总停滞的研究线。\n" +
			"1. 调用 branch_status，找出 own_status 为 stalled 的研究线（自身有待处理事项，但 3 天没有活动）。status 把子线也算在内，子线停滞时上级也是 stalled，上级不必重复列出。\n" +
			"2. 如果没有停滞的研究线，不要创建任何节点，只回复“没有停滞的研究线”。\n" +
			"3. 如果有，创建一个决策节点（create_unit，type decision，status open），标题“停滞的研究线：<日期>”，正文按研究线列出：研究线名、待处理事项（用 get_unit 读标题）、最近活动时间，并给出选项：继续推进 / 暂停 / 关闭这条研究线。\n" +
			"4. 不修改其他节点。",
	},
	{
		ID: "agent-patrol", Name: "Agent 会话轮巡", NameEN: "Agent session patrol", Mode: "suggest",
		Spec: Spec{Kind: "hours", Every: 2, TZOffset: 480},
		Prompt: "轮巡本项目中可见的活跃或待命 Agent 会话（含本人会话；若当前任务保存者为项目管理员，也包含同工程已共享 shared=true 的他人会话），检查进度并按需跟进。\n" +
			"规则：只有人为手工停止或关闭的会话才属于「已停止」（manually_stopped=true），已停止/已关闭会话一律跳过，无需巡检也严禁唤醒；正常回合结束且未手工停止的会话处于「已完成/待命」状态（standby=true），无异常时不无故打扰。\n" +
			"1. 调用 list_agent_sessions 列出当前活跃或待命的 Agent 会话（已手工停止/关闭的会话已自动排除）。\n" +
			"2. 对正在运行、长时间无更新（stalled）或状态不明的会话，调用 get_agent_session_status 查看近况、待审批项与报错。\n" +
			"3. 仅对确实需要汇报进展、解除卡顿或补齐 ARK 记录的会话调用 message_agent_session（kind=\"patrol\"，说明具体要核对什么），不要打扰正常推进中或已正常完成待命的会话。\n" +
			"4. 最后按会话汇总巡检结果：哪些正常/待命、哪些已发跟进消息（或建议发送）、哪些需要人工介入。",
	},
}

// InboxTemplate is the id of the template that sorts the owner's Inbox
// (the server runs it with the Inbox tools, not the project tools).
const InboxTemplate = "inbox-triage"

func init() {
	Templates = append(Templates, Template{
		ID: InboxTemplate, Name: "整理 Inbox", NameEN: "Sort the Inbox", Mode: "suggest",
		Spec: Spec{Kind: "hours", Every: 6, TZOffset: 480},
		Prompt: "整理我的 Inbox：为每条待处理的条目找到合适的工程。\n" +
			"1. 用 inbox_items 读取待处理条目，用 list_projects 读取我能写入的工程及其研究线和专题。\n" +
			"2. 对每条条目，用 search_project 在最可能的工程里找合适的上级节点（任务、问题或专题）。\n" +
			"3. 每条条目调用一次 propose_filing：工程、上级（可空）、研究线标签（可空）、节点类型、标题、交给哪个会话（可空）、把握（0 到 1）和一句理由。\n" +
			"4. 会话只从该工程的 sessions 中选：优先研究线或任务相同、正在运行的会话；没有合适的会话、工程允许新建（can_start_session）且条目需要智能体动手时写 new；只需记录的条目留空。\n" +
			"5. 拿不准时给出最可能的工程并把把握写低。建议出现在 Inbox 里，由我接受或修改。",
	})
}

// TemplateByID returns a template.
func TemplateByID(id string) (Template, bool) {
	for _, t := range Templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}
