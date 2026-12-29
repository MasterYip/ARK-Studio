// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package schedules

// Template is a built-in starting point; the person edits name, prompt and
// schedule before saving.
type Template struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NameEN   string `json:"name_en"`
	Prompt   string `json:"prompt"`
	Spec     Spec   `json:"schedule"`
	Mode     string `json:"mode"`
	Optional bool   `json:"optional,omitempty"`
	// Builtin: every project lists it as a task that is off until an admin
	// switches it on (saved with Template set to this id).
	Builtin           bool    `json:"builtin,omitempty"`
	TargetKind        string  `json:"target_kind,omitempty"`
	Platform          string  `json:"platform,omitempty"`
	SkipWhenIdle      bool    `json:"skip_when_idle,omitempty"`
	MaxDailyRuns      int     `json:"max_daily_runs,omitempty"`
	MaxDailyUSD       float64 `json:"max_daily_usd,omitempty"`
	CoalesceWindowSec int     `json:"coalesce_window_sec,omitempty"`
}

// RoadmapTemplate keeps the roadmap (Map page) up to date.
const RoadmapTemplate = "roadmap"

// AgentPatrolTemplate patrols active/standby Agent sessions visible to the
// task's saving owner (same visibility policy as the interactive Assistant).
const AgentPatrolTemplate = "agent-patrol"

// LineRoadmapTemplate is the legacy template id for line-level roadmap tasks
// (kept as a constant so previously saved tasks remain compatible; it is no
// longer listed as a separate built-in template alongside RoadmapTemplate).
const LineRoadmapTemplate = "line-roadmaps"

// roadmapPrompt is the built-in default prompt for the roadmap task.
// Style (T-0834, T-0857, T-1005, D-0724): plain, direct research wording (no
// git jargon); supports research-line lanes, named branches with start purpose,
// explicit merge points, and linear->sqrt soft budget with topology-preserving
// condensing instead of node deletion.
const roadmapPrompt = "维护本项目的路线图（地图页的“路线图”）：一行是一条主要研究线路（泳道只作为空间），点是关键转折（start 开始、ok 有效、merge 合流、turn 改变方向、fail 无效或停止），从左到右按时间。\n" +
	"1. 调用 get_roadmap 读取当前路线图、revision 和 limits。limits 是适合本项目规模的行数、点数和支线数（软建议而非硬上限：中小型阶段 scale_mode 为 linear 随规模偏线性增长，图足够大进入 sqrt 阶段后平滑收敛）。\n" +
	"2. 用 branch_status、search_units 和 get_unit 找出上次更新之后的新结果：实验结论、做出的决定、方向的改变，以及新开出的探索支线或支线合流。只收关键转折，日常进展不收。\n" +
	"3. 在原路线图上增量修改，已有点的 id 不要改：补上新的转折点，更新各条研究线路的 now 和 next。每个点的 sources 写 1 到 8 个真实节点，from 写它承接的、不晚于它的点。还没有路线图时，按主要研究线路建行（name 写线路名，question 或 purpose 写核心研究目的），从项目开始画起。\n" +
	"4. 表达分叉与合流：当某条线路派生出独立的并行尝试或替代方案时，用支线表达——给这些点写上相同的 branch_id（简短稳定编号）、branch_name（简短平实的支线名，<=16 字）、branch_purpose（本支线的研究目的，画布会在该支线起点开头展示），并保留 branch（1..6）方便兼容；也可在 lane.branches 中登记支线名称、研究目的、parent（从哪条支线派生）与状态（active / merged / dropped）。当支线结论汇入主线或其他线路（同线路或跨线路）时，建一个 kind 为 merge 的合流点，from 至少列出 2 个汇入的上游点 id；被搁置不再推进的支线以 kind 为 fail 收尾。界面和内容只用“主线、支线、分叉、合流、搁置”等自然研究用语，不要堆砌版本控制行话。\n" +
	"5. 严禁为了压点数而直接删除已有节点（避免破坏路线图的拓扑形状与因果链）。当规模接近或超过 limits（尤其是大图进入 scale_mode=sqrt 阶段）时，优先“缩并”而非删除：把同一主线或支线上连续的次要中间过程节点合并为一个阶段汇总节点——保留其中最早或核心节点的 id、把被缩并点的 sources 合并保留、并将下游节点的 from 无损接续到缩并后的节点；起点、分叉点、转向点（turn）、合流点（merge）与搁置终点（fail）必须完整保留，不得删除。\n" +
	"6. 有改动时只调用一次 save_roadmap，roadmap 写完整文档，base_revision 用读到的 revision；它只生成待人工验收的路线图建议卡片（不会直接改动已生效路线图），由人在「地图 › 路线图」预览并接受后才生效；它返回 warnings 时按提示优先缩并不关键的连续中间节点后再调用，不要靠删节点凑数。没有新的转折就不要调用，只回复“路线图无需更新”。\n" +
	"7. 最后总结：新增、修改与缩并了哪些点、支线与合流，各条研究线路现在的状态。\n" +
	"用语：语言平实、直接，少用晦涩行话和自行编造的缩写。专有名词和通用领域术语（如 DAgger、BC、PPO 等）可以原样使用，不要强行翻译或回避。控制缩写：如果必须使用缩写，第一次出现时用括号写出全称或解释清楚（类似论文首次出现时给出全称）。路线图的行名、问题/研究目的、支线名、now/next，以及点的标题、说明和最后总结都按这个要求写。"

// legacyRoadmapPromptV3 is the T-0857 default roadmap prompt before T-1005
// introduced the linear->sqrt soft budget and explicit condense-not-delete rule.
const legacyRoadmapPromptV3 = "维护本项目的路线图（地图页的“路线图”）：一行是一条主要研究线路（泳道只作为空间），点是关键转折（start 开始、ok 有效、merge 合流、turn 改变方向、fail 无效或停止），从左到右按时间。\n" +
	"1. 调用 get_roadmap 读取当前路线图、revision 和 limits。limits 是适合本项目规模的行数、点数和支线数（随项目变大而放宽，是建议，不是硬上限）。\n" +
	"2. 用 branch_status、search_units 和 get_unit 找出上次更新之后的新结果：实验结论、做出的决定、方向的改变，以及新开出的探索支线或支线合流。只收关键转折，日常进展不收。\n" +
	"3. 在原路线图上增量修改，已有点的 id 不要改：补上新的转折点，更新各条研究线路的 now 和 next。每个点的 sources 写 1 到 8 个真实节点，from 写它承接的、不晚于它的点。还没有路线图时，按主要研究线路建行（name 写线路名，question 或 purpose 写核心研究目的），从项目开始画起。\n" +
	"4. 表达分叉与合流：当某条线路派生出独立的并行尝试或替代方案时，用支线表达——给这些点写上相同的 branch_id（简短稳定编号）、branch_name（简短平实的支线名，<=16 字）、branch_purpose（本支线的研究目的，画布会在该支线起点开头展示），并保留 branch（1..6）方便兼容；也可在 lane.branches 中登记支线名称、研究目的、parent（从哪条支线派生）与状态（active / merged / dropped）。当支线结论汇入主线或其他线路（同线路或跨线路）时，建一个 kind 为 merge 的合流点，from 至少列出 2 个汇入的上游点 id；被搁置不再推进的支线以 kind 为 fail 收尾。界面和内容只用“主线、支线、分叉、合流、搁置”等自然研究用语，不要堆砌版本控制行话。\n" +
	"5. 规模尽量不超过 limits；超过时合并次要的点或相近的线路，不要删掉关键转折。\n" +
	"6. 有改动时只调用一次 save_roadmap，roadmap 写完整文档，base_revision 用读到的 revision；它只生成待人工验收的路线图建议卡片（不会直接改动已生效路线图），由人在「地图 › 路线图」预览并接受后才生效；它返回 warnings 时按提示精简后再调用。没有新的转折就不要调用，只回复“路线图无需更新”。\n" +
	"7. 最后总结：新增和修改了哪些点、支线与合流，各条研究线路现在的状态。\n" +
	"用语：语言平实、直接，少用晦涩行话和自行编造的缩写。专有名词和通用领域术语（如 DAgger、BC、PPO 等）可以原样使用，不要强行翻译或回避。控制缩写：如果必须使用缩写，第一次出现时用括号写出全称或解释清楚（类似论文首次出现时给出全称）。路线图的行名、问题/研究目的、支线名、now/next，以及点的标题、说明和最后总结都按这个要求写。"

// legacyRoadmapPromptV2 is the T-0834 default roadmap prompt before T-0857
// added branch purpose and merge guidance.
const legacyRoadmapPromptV2 = "维护本项目的路线图（地图页的“路线图”）：一行是一个研究问题，点是关键转折（start 开始、ok 成功、fail 失败、turn 转向），从左到右按时间。\n" +
	"1. 调用 get_roadmap 读取当前路线图、revision 和 limits。limits 是适合本项目规模的行数、点数和支线数（随项目变大而放宽，是建议，不是硬上限）。\n" +
	"2. 用 branch_status、search_units 和 get_unit 找出上次更新之后的新结果：实验结论、做出的决定、方向的改变。只收关键转折，日常进展不收。\n" +
	"3. 在原路线图上增量修改，已有点的 id 不要改：补上新的转折点，更新各行的 now 和 next。每个点的 sources 写 1 到 8 个真实节点，from 写它承接的、不晚于它的点。还没有路线图时，按研究问题建行，从项目开始画起。\n" +
	"4. 规模尽量不超过 limits；超过时合并次要的点或相近的问题，不要删掉关键转折。\n" +
	"5. 有改动时只调用一次 save_roadmap，roadmap 写完整文档，base_revision 用读到的 revision；它返回 warnings 时按提示精简后再调用。没有新的转折就不要调用，只回复“路线图无需更新”。\n" +
	"6. 最后总结：新增和修改了哪些点，各行现在的状态。\n" +
	"用语：语言平实、直接，少用晦涩行话和自行编造的缩写。专有名词和通用领域术语（如 DAgger、BC、PPO 等）可以原样使用，不要强行翻译或回避。控制缩写：如果必须使用缩写，第一次出现时用括号写出全称或解释清楚（类似论文首次出现时给出全称）。路线图的行名、问题、now/next，以及点的标题、说明和最后总结都按这个要求写。"

// legacyRoadmapPrompt is the earlier default roadmap prompt (567 characters).
// It is kept only to migrate saved roadmap tasks whose prompt still exactly
// equals this default; customized prompts are never touched.
const legacyRoadmapPrompt = "维护本项目的路线图（地图页的“路线图”）：一行是一个研究问题，点是关键转折（start 开始、ok 成功、fail 失败、turn 转向），从左到右按时间。\n" +
	"1. 调用 get_roadmap 读取当前路线图、revision 和 limits。limits 是适合本项目规模的行数、点数和支线数（随项目变大而放宽，是建议，不是硬上限）。\n" +
	"2. 用 branch_status、search_units 和 get_unit 找出上次更新之后的新结果：实验结论、做出的决定、方向的改变。只收关键转折，日常进展不收。\n" +
	"3. 在原路线图上增量修改，已有点的 id 不要改：补上新的转折点，更新各行的 now 和 next。每个点的 sources 写 1 到 8 个真实节点，from 写它承接的、不晚于它的点。还没有路线图时，按研究问题建行，从项目开始画起。\n" +
	"4. 规模尽量不超过 limits；超过时合并次要的点或相近的问题，不要删掉关键转折。\n" +
	"5. 有改动时只调用一次 save_roadmap，roadmap 写完整文档，base_revision 用读到的 revision；它返回 warnings 时按提示精简后再调用。没有新的转折就不要调用，只回复“路线图无需更新”。\n" +
	"6. 最后总结：新增和修改了哪些点，各行现在的状态。"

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
		ID: RoadmapTemplate, Name: "维护路线图", NameEN: "Maintain the roadmap", Mode: "suggest", Builtin: true,
		Spec:   Spec{Kind: "weekly", At: "09:00", Weekday: 1, TZOffset: 480},
		Prompt: roadmapPrompt,
	},
	{
		ID: AgentPatrolTemplate, Name: "Agent 会话轮巡", NameEN: "Agent session patrol", Mode: "suggest",
		Spec: Spec{Kind: "hours", Every: 2, TZOffset: 480},
		Prompt: "轮巡本项目中可见的活跃或待命 Agent 会话（权限与交互式 Assistant 一致：含任务保存者本人私有/共享会话；若当前任务保存者为项目管理员，也包含同工程已共享 shared=true 的他人会话；他人私有会话不可见），检查进度并按需跟进。\n" +
			"隐私：鉴权模式下，若本次轮巡触及本人私有（shared=false）会话，本次运行摘要、transcript 与建议仅对任务保存者本人可见，不会公开给其他成员。\n" +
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

// RoadmapHeartbeatTemplate is a coding-session heartbeat template linked to
// F-0246 / /api/agent/v1/roadmap (distinct from T-0754's assistant-mode "roadmap"
// template id so both coexist without conflict).
const RoadmapHeartbeatTemplate = "roadmap-heartbeat"

func init() {
	Templates = append(Templates,
		Template{
			ID:                RoadmapHeartbeatTemplate,
			Name:              "路线图定期维护心跳（编码会话）",
			NameEN:            "Roadmap periodic maintenance heartbeat (coding session)",
			Mode:              "suggest",
			TargetKind:        TargetSession,
			Platform:          "claude",
			SkipWhenIdle:      true,
			MaxDailyRuns:      4,
			MaxDailyUSD:       2.0,
			CoalesceWindowSec: DefaultCoalesceSecs,
			Spec:              Spec{Kind: "hours", Every: 12, TZOffset: 480},
			Prompt: "以编码会话心跳模式定期维护本项目路线图（衔接 F-0246）：\n" +
				"1. 调用 GET /api/agent/v1/roadmap 读取当前 revision、roadmap 与 limits（中小型项目 scale_mode=linear 偏线性增长，大图进入 scale_mode=sqrt 后平滑收敛）。\n" +
				"2. 读取近期新增或完成的实验结论、关键决策（D-*）与研究线变更，确认是否有值得收录的里程碑转折、支线分叉或合流；若无实质进展直接汇报“路线图无需更新”并结束。\n" +
				"3. 若有新增里程碑，沿用已有节点 id 做增量更新：并行探索支线写明 branch_id / branch_name / branch_purpose（并保留 branch 1..6 兼容），多线汇入使用 kind=\"merge\" 且 from 至少包含 2 个上游点，搁置支线以 fail 收尾；严禁为压点数而直接删除已有节点破坏拓扑，超限时优先把同一线路/支线上连续的次要中间节点缩并为阶段汇总节点（合并 sources 并保持下游 from 连通）；使用平实研究用语并调用 POST /api/agent/v1/roadmap（携带 base_revision 乐观锁）。该接口只生成待人工确认的路线图验收卡片，不会直接改动已生效路线图，返回 {proposed:true, run, review_unit, ...}；若返回 409 ROADMAP_CHANGED 则重新拉取再合并。\n" +
				"4. 严禁自动通过 review 节点或置 done，也不得调用任何接口接受路线图建议；最终由真人在「地图 › 路线图」预览并接受后生效；总结本次路线图建议内容与验收卡片 run。",
		},
		Template{
			ID: InboxTemplate, Name: "整理 Inbox", NameEN: "Sort the Inbox", Mode: "suggest",
			Spec: Spec{Kind: "hours", Every: 6, TZOffset: 480},
			Prompt: "整理我的 Inbox：为每条待处理的条目找到合适的工程。\n" +
				"1. 用 inbox_items 读取待处理条目，用 list_projects 读取我能写入的工程及其研究线和专题。\n" +
				"2. 对每条条目，用 search_project 在最可能的工程里找合适的上级节点（任务、问题或专题）。\n" +
				"3. 每条条目调用一次 propose_filing：工程、上级（可空）、研究线标签（可空）、节点类型、标题、交给哪个会话（可空）、把握（0 到 1）和一句理由。\n" +
				"4. 会话只从该工程的 sessions 中选：优先研究线或任务相同、正在运行的会话；没有合适的会话、工程允许新建（can_start_session）且条目需要智能体动手时写 new；只需记录的条目留空。\n" +
				"5. 拿不准时给出最可能的工程并把把握写低。建议出现在 Inbox 里，由我接受或修改。",
		},
	)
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
