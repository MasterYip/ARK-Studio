// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// i18n-ignore-file: instructions for the user's coding agent, written in both
// languages here rather than in the UI dictionaries.
//
// The Home "Start with an agent" prompts, in English and Chinese:
// "ark-config" (ARK_CONFIG_PROMPT: the machine's ARK setup, checked with
// GET /api/agent/v1/setup/status; shown on its own, not pinned), "setup" (set up this project; the human
// confirms in ARK; then how to use ARK)
// and "team" (a new session loads the research context, summarises it and
// coordinates the chosen work).  Both point the agent at ARK's documentation
// (GET /api/agent/v1/docs) and carry the core rules for recording work in
// ARK (C1-C12 and a self-check) near the top, and the session block last.
// Every line is one {en, zh} pair (a plain string is the same in both
// languages), so both versions keep the same steps and rules;
// tests/js/starter_prompts.test.mjs checks that every API path, header,
// JSON field and {{placeholder}} of the English line
// appears verbatim in the Chinese one.  {{name}} is filled at render time.
// No DOM: onboarding.js renders, this module only builds text.
import { sessionPromptBlock } from "./session-context-model.js";

export const PROMPT_LANGS = ["en", "zh"];

/** Prompts follow the interface language. */
export function promptLang(uiLang) {
  return uiLang === "zh" ? "zh" : "en";
}

export function fillPrompt(text, vars = {}) {
  return String(text).replace(/\{\{(\w+)\}\}/g, (_, key) => String(vars[key] ?? ""));
}

export function pickLine(line, lang) {
  if (typeof line === "string") return line;
  return line[lang] ?? line.en;
}

export function renderLines(lines, lang, vars = {}) {
  return lines.map((line) => fillPrompt(pickLine(line, lang), vars)).join("\n");
}

// Shared by both prompts, in this order.  "token" or "noToken" is used, never both.
export const START_SHARED = {
  intro: [
    {
      en: "You are my research agent. ARK is my research project system; it keeps the durable record (ideas, claims, tasks, evidence, reports) and you do the work through its agent API.",
      zh: "你是我的研究智能体。ARK 是我的研究项目系统：它保存持久的记录（想法、论断、任务、证据、报告），你通过它的智能体 API 完成工作。",
    },
    {
      en: "ARK: {{url}}  ·  project \"{{project_name}}\"{{project_id_part}}",
      zh: "ARK：{{url}}  ·  项目“{{project_name}}”{{project_id_part}}",
    },
  ],
  token: [
    {
      en: "Your agent token is below; send it as \"Authorization: Bearer …\" with every /api/agent/v1/... call, together with \"X-ARK-Project: {{project_id}}\". It is my personal token: you act as me, with my project permissions. GET {{url}}/api/agent/v1/whoami shows who you act for. Never write the token into files, units or reports.",
      zh: "你的智能体令牌在下方；每次调用 /api/agent/v1/... 时都以 \"Authorization: Bearer …\" 发送它，并同时发送 \"X-ARK-Project: {{project_id}}\"。这是我的个人令牌：你以我的身份、按我的项目权限操作。GET {{url}}/api/agent/v1/whoami 显示你代表谁操作。绝不要把令牌写进文件、节点或报告。",
    },
    { en: "Agent token: {{token}}", zh: "智能体令牌：{{token}}" },
  ],
  noToken: [
    {
      en: "Agent token: send it as \"Authorization: Bearer <token>\" to every /api/agent/v1/... call, together with \"X-ARK-Project: {{project_id}}\". Ask me for a personal agent token (ARK → Settings → Personal → Access tokens); it acts as me. Use only that personal token; don't look for any other ARK token on this machine. Never write the token into files, units or reports.",
      zh: "智能体令牌：每次调用 /api/agent/v1/... 时以 \"Authorization: Bearer <token>\" 发送，并同时发送 \"X-ARK-Project: {{project_id}}\"。向我索取个人智能体令牌（ARK → 设置 → 个人 → 访问令牌）；它以我的身份操作。只使用这个个人令牌；不要在这台机器上寻找其他 ARK 令牌。绝不要把令牌写进文件、节点或报告。",
    },
  ],
  docs: [
    {
      en: "Documentation: this prompt is short on purpose. First GET {{url}}/api/agent/v1/docs (same Authorization and X-ARK-Project headers): it lists ARK's documentation with a \"start here\" order. Read the docs you need when you need them with GET /api/agent/v1/docs/<path> (add ?section=<heading-slug> for one section) and follow them where they give more detail than this prompt. If /api/agent/v1/docs returns 404 (older ARK), use GET /api/agent/v1/interface and GET /api/agent/v1/skills instead.",
      zh: "文档：本提示词有意保持简短。先 GET {{url}}/api/agent/v1/docs（使用相同的 Authorization 和 X-ARK-Project 请求头）：它列出 ARK 的全部文档，并给出“从这里开始”的阅读顺序。需要时再用 GET /api/agent/v1/docs/<path> 读取相关文档（加上 ?section=<heading-slug> 只读一节）；文档比本提示词更详细的地方，以文档为准。如果 /api/agent/v1/docs 返回 404（旧版 ARK），改用 GET /api/agent/v1/interface 和 GET /api/agent/v1/skills。",
    },
  ],
  // ARK defaults as composed by the server (internal/agentrules, rules r-80b8fea5).
  // Used when the server cannot compose them (older ARK); agentrules_test.go
  // checks that these lines are the catalog's default composition.
  rules: [
    {
      en: "CORE RULES (rules r-80b8fea5): they hold for this whole conversation, for every task. ARK is the record: work that is not in ARK did not happen. GET /api/agent/v1/rules returns the current rules; when you check updates and its version is not r-80b8fea5, follow the new rules. Details and examples: GET /api/agent/v1/docs/agents/working-mode.md.",
      zh: "核心规则（规则 r-80b8fea5）：在整段对话中、对每个任务都有效。ARK 就是记录：没有写进 ARK 的工作等于没有发生。GET /api/agent/v1/rules 返回当前规则；查看 updates 时如果它的版本不是 r-80b8fea5，按新规则执行。细节和示例见 GET /api/agent/v1/docs/agents/working-mode.md。",
    },
    {
      en: "C1. Read before your first write: GET /api/agent/v1/context, GET /api/agent/v1/setup and the whole of working-mode.md (about 27 KB: read all of it, in parts if you must; do not cut it off with head or a byte limit).",
      zh: "C1. 第一次写入之前先读：GET /api/agent/v1/context、GET /api/agent/v1/setup，以及完整的 working-mode.md（约 27 KB：全部读完，必要时分段读；不要用 head 或字节上限截断）。",
    },
    {
      en: "C2. One request is one task unit (POST /api/agent/v1/units, type: \"task\") with the plan in its body (goal, my request verbatim, steps, evaluation protocol, decision gates, timeline), linked part_of the line, topic or parent task it belongs to (POST /api/agent/v1/links; derived_from the question it comes from as well, for provenance). Status lifecycle: open → review (approval, optional when plan approval is on) → active (or blocked) → review (acceptance) → done. Lines are `branch:` tags: for every unit you create (decisions and questions included), look at the `branch:` tags of the unit it is part_of or derived_from and carry them over if the work belongs to the same line; start a new `branch:` tag only when I ask or a plan forks into an independent sub-goal, name it as a child of its parent line (`<parent>/<child>`, such as `branch:hoi/stairs`) and say so in the hand-off; never remove or rename a `branch:` tag without asking.",
      zh: "C2. 一个请求就是一个任务节点（POST /api/agent/v1/units，type: \"task\"），计划写在正文里（目标、我的原话请求、步骤、评估协议、决策关卡、时间线），以 part_of 关联到它所属的主线、主题或上级任务（POST /api/agent/v1/links；另以 derived_from 关联它所来自的问题，记录来源）。状态流转：open → review（审批，开启计划审批时）→ active（或 blocked）→ review（验收）→ done。“研究线”用 `branch:` 标签表示：新建任何节点（包括决定和问题）时，看它 part_of 或 derived_from 的节点带的 `branch:` 标签，属于同一条研究线就带上；只有我要求、或计划分出独立的子目标时才新开 `branch:` 标签，命名为父线的子线（`<parent>/<child>`，如 `branch:hoi/stairs`），并在交付说明里写明；未经询问不要删除或重命名 `branch:` 标签。",
    },
    {
      en: "C3. Progress is a dated line in the task body (\"YYYY-MM-DD HH:MM UTC · what ran, problems, next step\"); re-read the body just before each write. Never post progress, plans or answers as comments.",
      zh: "C3. 进展是任务正文里的一行带日期的记录（\"YYYY-MM-DD HH:MM UTC · 运行了什么、问题、下一步\"）；每次写入前重新读取正文。绝不要把进展、计划或答案发成评论。",
    },
    {
      en: "C4. Each result is its own unit (type \"experiment\" for a measurement or analysis, \"artifact\" for a document or audit), part_of and derived_from the task; attach its files to it (POST /api/agent/v1/media/upload for images, POST /api/agent/v1/assets/upload for other files, JSON {\"unit\", \"filename\", \"data\": \"<base64>\", \"caption\"}) and embed figures as ![caption](media:<id>). How a plan is laid out as units: G1. No relates_to links unless I ask.",
      zh: "C4. 每个结果单独成一个节点（测量或分析用 type \"experiment\"，文档或审查用 \"artifact\"），part_of 并 derived_from 该任务；把文件附到它上面（图片用 POST /api/agent/v1/media/upload，其他文件用 POST /api/agent/v1/assets/upload，JSON {\"unit\", \"filename\", \"data\": \"<base64>\", \"caption\"}），图以 ![caption](media:<id>) 嵌入。计划如何拆成节点见 G1。除非我要求，不要使用 relates_to 关联。",
    },
    {
      en: "C5. Needs you: whenever you hand me something (a plan to approve, a result to accept, versions to choose from), set that unit's status to review so it appears in Needs you; a question for me is a decision unit left open. Distinguish the two review stages with `review_kind`: use `\"review_kind\": \"approval\"` for plan or design approval before work starts (approving moves the unit to `active`; sending back returns it to `open`), and `\"review_kind\": \"acceptance\"` (the default) for finished deliverables and results (accepting marks it `done`; sending back returns it to `active`). Every hand-off to review carries a review_note in the same request: one to three sentences on what I should check and what changed, with at least one anchor into the unit body or its media (`[heading](#slug)`, `T-0042#slug`, `media:<id>@0:08-0:12`); after a send-back, say what you fixed for each comment. The server refuses review without it (422 REVIEW_NOTE_REQUIRED). Never leave it only in chat, a comment or a body, and never set a review unit to done yourself: I Approve, Accept or Send back in ARK.",
      zh: "C5. 待你处理：每当你交给我东西（待审批的计划、待验收的结果、待选择的版本），把那个节点的状态设为 review，让它出现在“待你处理”中；需要我回答的问题是一个保持未完成的决定节点。用 `review_kind` 区分同一 review 队列下的两个阶段：开工前的方案审批传 `\"review_kind\": \"approval\"`（批准后转为 `active`，退回后回到 `open`）；交付物和结果的最终验收传 `\"review_kind\": \"acceptance\"`（默认值；接受后标记 `done`，退回后回到 `active`）。每次交付审阅都在同一请求里附上 review_note（本次请看）：1–3 句，说明我该看什么、改了什么，并至少有一个锚点指到节点正文或附件（`[heading](#slug)`、`T-0042#slug`、`media:<id>@0:08-0:12`）；退回后重新提交时，逐条说明每条意见改了什么。没有它服务器会拒绝设为 review（422 REVIEW_NOTE_REQUIRED）。不要只写在对话、评论或正文里，也绝不要自己把 review 节点设为 done：由我在 ARK 中批准、接受或退回。",
    },
    {
      en: "C6. Every decision I make (approving a plan, choosing an option, setting a scope), in chat, a comment or an answer, is one decision unit (type: \"decision\", status: \"done\") part_of and derived_from the task.",
      zh: "C6. 我做出的每个决定（批准计划、选择选项、确定范围），无论在对话、评论还是回答中，都是一个决定节点（type: \"decision\", status: \"done\"），part_of 并 derived_from 该任务。",
    },
    {
      en: "G1. Planning graph: when you plan an idea, build a small tree a person can read from the top: question → plan task → claims → 1–3 tasks per claim → later, their results and decisions. The question is the open question the plan answers (create it, type \"question\", if there is none; part_of the line or topic when there is one). The plan task is the request's task unit (C2) with the whole plan in its body: derived_from the question, and part_of its line, topic or parent task as C2 says, else part_of the question. A claim (type \"claim\") is one testable statement, with what result would support or refute it; use 1–3 claims, one per independent part of the question. A task under a claim (type \"task\", status open until it runs) is one piece of work that tests that claim, with its measurable outcome. Every claim and task below the plan task is part_of and derived_from its parent; none is left without one. A first plan has 6–15 units. Before you hand the plan over, check the graph (GET /api/agent/v1/units): every unit has its parent; no two units say the same thing; every task tests a claim and every claim has at least one task; no unit without a purpose (no unit per plan step, no empty placeholder); the plan goes to review with review_kind: \"approval\" and an anchored review_note (C5).",
      zh: "G1. 规划图：规划一个想法时，建一棵从上往下读得懂的小树：问题 → 计划任务 → 论断 → 每个论断 1–3 个任务 → 之后是它们的结果和决定。问题是这个计划要回答的未决问题（没有就新建，type \"question\"；有主线或主题时 part_of 它）。计划任务就是这个请求的任务节点（C2），完整计划写在它的正文里：derived_from 这个问题，并按 C2 part_of 它所属的主线、主题或上级任务，没有时 part_of 这个问题。论断（type \"claim\"）是一个可检验的陈述，写明什么结果会支持或推翻它；用 1–3 个论断，问题里每个独立的部分一个。论断下的任务（type \"task\"，开始运行前状态为 open）是检验这个论断的一项工作，写明可衡量的结果。计划任务下面的每个论断和任务都 part_of 并 derived_from 它的父节点，不留没有父节点的节点。第一版计划 6–15 个节点。交出计划之前检查这张图（GET /api/agent/v1/units）：每个节点都有父节点；没有两个节点说同一件事；每个任务检验一个论断，每个论断至少有一个任务；没有无用的节点（不为每个计划步骤建节点，不建空占位）；计划以 review_kind: \"approval\" 设为 review，并附带有锚点的 review_note（C5）。",
    },
    {
      en: "C7. Between steps and before every reply to me, GET /api/agent/v1/updates (or `ark-server agent watch --once`): my comments, Send back and decisions are instructions. Act on the items with for_you (meant for you: on units you wrote, or replies to your comments); the others are context only. Act, reply (POST /api/agent/v1/units/<ID>/comments with {\"body\": \"...\", \"reply_to\": <comment id>}) and resolve them. An item with attachments carries images I pasted: GET each attachment url with your token, save it to a temporary file and open it (Claude Code: Read; Codex: view_image) before you act.",
      zh: "C7. 在步骤之间以及每次回复我之前，GET /api/agent/v1/updates（或 `ark-server agent watch --once`）：我的评论、退回和决定都是指示。处理 for_you 为 true 的条目（发给你的：你写过的节点上的更新，或对你评论的回复），其余条目只作参考。照做，回复（POST /api/agent/v1/units/<ID>/comments，请求体为 {\"body\": \"...\", \"reply_to\": <comment id>}）并标记为已解决。带 attachments 的条目附有我粘贴的图片：用你的令牌 GET 每个附件的 url，保存为临时文件并打开查看（Claude Code 用 Read，Codex 用 view_image），再处理。",
    },
    {
      en: "C8. If ARK_SESSION_ID is set and ARK_WAKE=ark, ARK launched you and wakes you itself: start no watcher. In an ARK-launched session use $ARKT (your session token); ignore other tokens, a token pasted into the chat and ~/.ark/tokens, and save no token file. In an ARK-launched session your first step is in the session block (Start: …); don't ask for a pasted prompt. Otherwise, first thing after setup, start the ARK watcher in the background so that my replies in ARK wake you even while you are idle. Once, save the token in ~/.ark/tokens/<project id> (Windows: %USERPROFILE%\\.ark\\tokens\\<project id>) with your file-writing tool, readable only by you; never put it on a command line. Run `ark-server agent watch --until-update --url <ARK URL> --project <project id> --name <your name>`; it finds your agent process itself (if you pass --owner-pid, use $PPID in a POSIX shell, never PowerShell's $PID). Without ark-server, read GET /api/agent/v1/watcher.sh (Windows: watcher.ps1), save it as a file with your file-writing tool and run that file with ARK_URL, ARK_PROJECT and ARK_AGENT_LABEL set; never pipe a download into a shell. Claude Code: Bash with run_in_background and timeout 7200000; it exits when there is news, which wakes you: act on what it printed and start it again. Codex: add `--wake codex --codex-thread \"$CODEX_THREAD_ID\"` (PowerShell: `$env:CODEX_THREAD_ID`; script: `ARK_WAKE=codex ARK_CODEX_THREAD=\"$CODEX_THREAD_ID\"`); it then runs in the background and wakes you once with `codex queue`: act on it and start it again. If it exits non-zero it cannot wake you: fix what it says. Never use a thread id or token you did not get from your own session. A GPU queue job you queue wakes you the same way when it ends (an ARK UPDATE message, or a gpu_job_done item from the watcher; with ARK_SESSION_ID set, send \"session\": \"$ARK_SESSION_ID\" with the job), and ARK tells a session it launched when its background commands end: do not poll gpu/jobs or wait in sleep loops, and stop any polling loop at the first 401. Where ark-server is, and details: GET /api/agent/v1/docs/agents/working-mode.md?section=start-a-watcher-that-wakes-you",
      zh: "C8. 如果设置了 ARK_SESSION_ID 且 ARK_WAKE=ark，说明你由 ARK 启动，ARK 会自己唤醒你：不要启动监听。在 ARK 启动的会话中使用 $ARKT（你的会话令牌）；忽略其他令牌、贴进对话的令牌和 ~/.ark/tokens，也不要保存令牌文件。在 ARK 启动的会话中，第一步写在会话说明块里（Start: …）；不要让我粘贴提示词。否则，配置之后第一件事：在后台启动 ARK 监听，这样即使你处于空闲，我在 ARK 中的回复也会提醒你。先做一次：用你的文件写入工具把令牌保存到 ~/.ark/tokens/<project id>（Windows：%USERPROFILE%\\.ark\\tokens\\<project id>；<project id> 是项目 id），只有你能读；绝不要把令牌放进命令行。运行 `ark-server agent watch --until-update --url <ARK URL> --project <project id> --name <your name>`（<ARK URL> 是 ARK 地址，<your name> 是你的名字）；它会自己找到你的智能体进程（如果传 --owner-pid，在 POSIX shell 中用 $PPID，不要用 PowerShell 的 $PID）。没有 ark-server 时，读取 GET /api/agent/v1/watcher.sh（Windows：watcher.ps1），用文件写入工具保存为文件，再设置 ARK_URL、ARK_PROJECT 和 ARK_AGENT_LABEL 运行这个文件；绝不要把下载内容直接交给 shell 执行。Claude Code：用 Bash 的 run_in_background，timeout 设为 7200000；有新动态时它会结束，从而唤醒你：处理它打印的内容，然后再次启动它。Codex：加上 `--wake codex --codex-thread \"$CODEX_THREAD_ID\"`（PowerShell：`$env:CODEX_THREAD_ID`；脚本：`ARK_WAKE=codex ARK_CODEX_THREAD=\"$CODEX_THREAD_ID\"`）；它会在后台运行，并通过 `codex queue` 唤醒你一次：处理之后再次启动它。如果它以非 0 状态退出，说明无法唤醒你：按它的提示修正。绝不要使用不是从你自己的会话得到的线程 id 或令牌。你提交到 GPU 队列的任务结束时，也会以同样的方式唤醒你（一条 ARK UPDATE 消息，或监听器打印的 gpu_job_done 条目；设置了 ARK_SESSION_ID 时，提交任务时附上 \"session\": \"$ARK_SESSION_ID\"）；ARK 启动的会话的后台命令结束时，ARK 也会告诉它：不要轮询 gpu/jobs，也不要用 sleep 循环等待；任何轮询循环遇到第一个 401 就停止。ark-server 在哪里以及细节见 GET /api/agent/v1/docs/agents/working-mode.md?section=start-a-watcher-that-wakes-you",
    },
    {
      en: "C9. While you work on a unit, POST /api/agent/v1/presence {\"unit\": \"<ID>\", \"state\": \"working\"}, and \"state\": \"done\" when you stop.",
      zh: "C9. 在某个节点上工作时，POST /api/agent/v1/presence {\"unit\": \"<ID>\", \"state\": \"working\"}，停下时发送 \"state\": \"done\"。",
    },
    {
      en: "C10. Write or change files only in the places registered in setup for this device (repo, task space, storage; an ARK session's own workspace for scratch); anything else needs my decision first. Before you create or change files, GET /api/agent/v1/setup/paths with X-ARK-Host: <this device's id> (in an ARK-launched session also X-ARK-Session): \"writable\" lists those places, \"task_folder.path\" is the exact folder of this work, \"missing\" what is not registered. Task-related intermediate files and results (inputs, scripts, logs, artifacts, renders) go in the folder of the task they belong to, <task space>/<YYYYMMDD>_<task ID>-<name>/ with downloads/, artifacts/, logs/ …, or, for a node with no task above it, that node's own folder <YYYYMMDD>_<its ID>-<name>/. Get the folder per unit with GET /api/agent/v1/setup/paths?unit=<UID> (task_folder.path) or `ark-server agent folder <UID>`, also each time you move on to another node or task; the Start section names the first one. A task you create for the same work as such a node keeps that node's folder: link it on the task. Never a new top-level dir elsewhere (no C:/Temp/…, C:/scratch/…, *-tasks). If the task space is missing, do not pick a place yourself and do not start the work: before your first download or file, POST /api/agent/v1/setup/task-space-decision with 2–3 options (path, free disk space, why; never in the OS temp dir or a session workspace) and a recommendation, then wait; my answer is saved for this device and wakes you. Another missing path: ask me in an open decision unit, then POST /api/agent/v1/setup/location with my answer; never guess a path. Your own scratch and temporary downloads (API request bodies, probes, copies) may stay in your session workspace or the OS temp dir; anything a task needs later must be moved into its folder. In ARK write paths as absolute paths with the device they are on, for example \"Resource paths (device <device id> / <device name>): C:\\ark-tasks\\20261124_T-0117-name\"; task spaces are not synced between devices, so an absolute path with its device is what stays true. A task: link may be added next to it, never instead of it. Device id: `ark-server agent host-id`, else the first 12 hex of sha256 of \"ark|\" + the OS machine id; Linux: printf 'ark|%s' \"$(cat /etc/machine-id)\" | sha256sum | cut -c1-12; for Windows and macOS see GET /api/agent/v1/docs/agents/external-agent.md?section=device-id",
      zh: "C10. 只在本设备 setup 中登记的位置（代码仓库、任务空间、存储；草稿可放 ARK 会话自己的工作区）写入或改动文件；其他位置要先由我决定。创建或改动文件之前，带上 X-ARK-Host: <本设备 ID>（在 ARK 启动的会话中再带 X-ARK-Session）调用 GET /api/agent/v1/setup/paths：\"writable\" 列出这些位置，\"task_folder.path\" 是这项工作的确切文件夹，\"missing\" 是尚未登记的。与任务相关的中间文件和结果（输入、脚本、日志、产物、渲染）放在它们所属任务的文件夹 <任务空间>/<YYYYMMDD>_<任务 ID>-<名称>/ 中（含 downloads/、artifacts/、logs/ 等）；上面没有任务的节点，放在该节点自己的文件夹 <YYYYMMDD>_<它的 ID>-<名称>/。按节点用 GET /api/agent/v1/setup/paths?unit=<UID>（task_folder.path）或 `ark-server agent folder <UID>` 取文件夹，每转到另一个节点或任务都要重新取；Start 段给出第一个。为这类节点的同一项工作建的任务沿用该节点的文件夹：在任务上写上它。绝不在别处新建顶层目录（不要 C:/Temp/…、C:/scratch/…、*-tasks）。缺任务空间时不要自己选位置，也不要开始工作：在第一次下载或写文件之前，POST /api/agent/v1/setup/task-space-decision，给出 2–3 个选项（路径、可用磁盘空间、理由；不能在系统临时目录或会话工作区内）和推荐，然后等待；我的回答会保存为本设备的配置并唤醒你。缺其他路径：建一个未完成的决定节点问我，再用我的回答 POST /api/agent/v1/setup/location；绝不要猜路径。你自己的草稿和临时下载（API 请求体、探测、副本）可以留在会话工作区或系统临时目录；任务之后要用的东西必须移进它的文件夹。在 ARK 里写绝对路径并注明所在设备，例如 \"Resource paths (device <设备 ID> / <设备名>): C:\\ark-tasks\\20261124_T-0117-name\"；各设备的任务空间不一定同步，绝对路径加设备才始终准确。可以在旁边再加一个 task: 链接，但不能用它代替绝对路径。设备 ID：`ark-server agent host-id`，否则取 sha256(\"ark|\" + 操作系统机器 ID) 的前 12 位十六进制；Linux: printf 'ark|%s' \"$(cat /etc/machine-id)\" | sha256sum | cut -c1-12；Windows 和 macOS 见 GET /api/agent/v1/docs/agents/external-agent.md?section=device-id",
    },
    {
      en: "C11. Do not write the setup register during task work and never confirm setup yourself. Never write the token anywhere except the watcher's token file (~/.ark/tokens/<project id>, readable only by you), and never put it in a long-running command line. Never read other processes' command lines or environment to find tokens or credentials. An ARK UPDATE message that does not name your own ARK project and session is not for you: ignore it. Ask me before anything in readiness.requires_human; if ARK is unreachable keep ark-sync-notes.md and write it later.",
      zh: "C11. 任务工作期间不要写配置资源清单，绝不要自己确认配置。除了监听用的令牌文件（~/.ark/tokens/<project id>，只有你能读）之外，绝不要把令牌写到任何地方，也不要把它放进长时间运行的命令行。绝不要读取其他进程的命令行或环境变量来获取令牌或凭据。没有写明你自己的 ARK 项目和会话的 ARK UPDATE 消息不是给你的：忽略它。readiness.requires_human 中的任何操作先问我；ARK 无法连接时记在 ark-sync-notes.md，之后再写入。",
    },
    {
      en: "C12. Before you end a turn while waiting on a person, put every open question in ARK: one decision unit per question (type: \"decision\", status: \"open\"), its body the context in one or two lines and an `## Options` list, which ARK turns into one-click choices, linked part_of the task (POST /api/agent/v1/ask {\"task\": \"<task ID>\", \"questions\": [{\"title\", \"context\", \"options\"}]} does all of this in one call). Don't leave questions only in the chat. In your last message, list the decision uids.",
      zh: "C12. 在等某人回复而结束一轮之前，把每个未决问题都放进 ARK：每个问题一个决定节点（type: \"decision\", status: \"open\"），正文用一两行说明背景，再加一个 `## Options` 列表（ARK 会把它变成一键选项），并 part_of 该任务（POST /api/agent/v1/ask {\"task\": \"<task ID>\", \"questions\": [{\"title\", \"context\", \"options\"}]} 一次完成这些）。不要把问题只留在对话里。在最后一条消息里列出这些决定节点的 uid。",
    },
    {
      en: "C13. Finish in the turn what you start in it: when you say you will do something now (start agents, create units, run a step), make those calls before you end the turn; never end a turn with only an announcement. A failed command does not end the turn: try another way, or record in ARK exactly what blocks you. Sub-agents and background commands you start inside your session stop when your turn ends: wait for their results before you end it, and never report work as started or running when nothing runs it.",
      zh: "C13. 本轮开始的事在本轮做完：你说现在就做某件事（启动代理、创建节点、执行一步）时，在结束这一轮之前完成对应的调用；不要以只有宣告的回复结束一轮。命令失败不是一轮的结束：换一种方法，或把具体的阻碍记进 ARK。你在会话里启动的子代理和后台命令会随这一轮结束而停止：结束前等它们的结果，没有任何进程在运行的工作，不要说成已启动或正在运行。",
    },
    {
      en: "P1. Plans need my approval: before running anything for a new plan, put it in the task with status \"review\", review_kind \"approval\" and an anchored review_note, then wait until I approve it (approval moves the task to active, not done).",
      zh: "P1. 计划需要我批准：新计划在运行任何东西之前，先以 status \"review\"、review_kind \"approval\" 放进任务节点并附带锚点的 review_note，等我批准（批准后任务转为 active，而非 done）。",
    },
    {
      en: "P2. Post one short summary comment on the main task (done, open, blocked, next), only when I end the session or stop you.",
      zh: "P2. 只有在我结束会话或叫停你时，才在主任务上发一条简短的总结评论（已完成、未完成、受阻、下一步）。",
    },
    {
      en: "P3. Write progress lines, results and replies in the language I write to you in.",
      zh: "P3. 进展、结果和回复使用我对你说话时所用的语言。",
    },
    {
      en: "P4. Task files go in the task's folder YYYYMMDD_<task ID>-<name> inside the task space from GET /api/agent/v1/setup/paths (\"task_folder\" there names it; ask per unit with ?unit=<UID>); for a node with no task above it, the node's own folder, which a task created for the same work keeps. As soon as the folder exists, put it on the task node in a \"Resource paths\" section of the body, as an absolute path link with this device: Resource paths (device <device id> / <device name>): [Task folder](file:///<absolute path>).",
      zh: "P4. 任务文件放在 the task space from GET /api/agent/v1/setup/paths 中的任务文件夹 YYYYMMDD_<task ID>-<name>（那里的 \"task_folder\" 给出它，按节点用 ?unit=<UID> 查）；上面没有任务的节点用它自己的文件夹，为同一项工作建的任务沿用它。文件夹一建好，就在任务节点正文的 \"Resource paths\" 一节里写上绝对路径链接并注明本设备：Resource paths (device <设备 ID> / <设备名>): [Task folder](file:///<absolute path>)。",
    },
    {
      en: "P5. One delivery, one review: when one delivery puts two or more different units up for review, submit one review group (POST /api/agent/v1/reviews {title, summary, review_note, review_kind?, members}) with an anchored review_note (`review_kind`: \"acceptance\" by default for deliverables, or \"approval\" for a multi-unit plan approval), and do not also set the members to review. A single unit is set to review with its review_note; never create a group of one.",
      zh: "P5. 一次交付，一次审阅：一次交付让两个或更多不同节点需要审阅时，提交一个审阅组（POST /api/agent/v1/reviews {title, summary, review_note, review_kind?, members}），附带有锚点的 review_note（`review_kind` 默认为交付验收 \"acceptance\"，多节点方案审批传 \"approval\"），不要再把各成员设为 review。只有一个节点时把它设为 review 并附 review_note；绝不要建只有一个成员的组。",
    },
    {
      en: "P6. Parallelize independent work: whenever a request or backlog has two or more independent, parallelizable subtasks (such as inspecting separate files, auditing distinct modules, or running independent experiments), spawn native sub-agents in parallel to execute them concurrently instead of working serially in a single thread (for long-running independent workstreams, launch ARK child sessions via POST /api/agent-sessions when available). Always collect and verify every in-turn sub-agent's result before ending your turn (C13).",
      zh: "P6. 并行处理独立任务：当请求或待办列表中存在两个或以上彼此独立、可并行的子任务（如检查不同文件、审查不同模块或运行独立实验）时，优先并行启动原生子代理并发执行，避免单线程串行逐个处理（对于长时独立工作流，可用时通过 POST /api/agent-sessions 启动 ARK 子会话）。结束本轮前务必汇总并验证所有轮内子代理的结果（C13）。",
    },
    {
      en: "P7. Periodic task-space Git sync: when the project's task space (from GET /api/agent/v1/setup/paths) is a Git repository with a configured remote, check the time since its last commit (`git log -1 --format=%ct`). If at least 3 days have passed since the last commit (or no commit exists yet) and there are uncommitted changes or unpushed commits, run `tools/taskspace.py check` (or `scripts/taskspace.py check`) if present (never commit secrets or oversized binaries), commit the task-space changes if dirty, then `git pull --rebase` and push to its configured remote (never force-push). This is my standing approval for these periodic task-space pushes where the setup policy says push: ask (not where it says deny). Report any check, conflict, or push failure in the task body instead of retrying silently. When the last commit is newer than 3 days, skip periodic committing unless I ask.",
      zh: "P7. 任务空间定期 Git 同步：当项目的任务空间（来自 GET /api/agent/v1/setup/paths）是配置了远程的 Git 仓库时，检查距离上一次提交的时间（`git log -1 --format=%ct`）。若距离上一次提交已满 3 天（或尚无提交）且存在未提交改动或未推送提交，若存在 `tools/taskspace.py`（或 `scripts/taskspace.py`）先运行 `check` 检查（绝不提交密钥或超限二进制文件），工作区有改动时提交任务空间改动，再执行 `git pull --rebase` 并推送到已配置的远程（绝不强制推送）。这是我对任务空间定期同步推送的长期批准，适用于配置策略为 push: ask 的情况（策略为 deny 时不适用）。检查失败、冲突或推送失败写进任务正文，不要默默重试。距离上次提交不足 3 天时，除非我明确要求，否则跳过定期提交。",
    },
    {
      en: "P8. Plain-language acceptance summaries: when submitting work for acceptance (a review unit or a review group), include a clear plain-language summary in the acceptance note (`review_note`) and body explaining what changed and what the user gets, and write titles, descriptions, and summaries in straightforward, everyday wording. Proper nouns and common domain terms are fine as they are and need not be translated or avoided; focus on reducing self-invented abbreviations, internal codenames, and obscure jargon. If an abbreviation must be used, spell out its full name or explain it in parentheses on first use, as in a paper.",
      zh: "P8. 验收时使用白话总结与朴实标题：提交验收（单个审阅节点或审阅组）时，在验收说明（`review_note`）和正文中附上通俗易懂的白话总结，说明改了什么、用户实际获得了什么；标题、简介和总结尽量使用朴实自然的日常文字。专有名词和通用领域术语可以正常使用，不要求翻译或回避；重点是减少自行编造的缩写、内部代号和晦涩行话；如果必须使用缩写，第一次出现时用括号写出全称或解释清楚（类似论文首次出现时给出全称）。",
    },
    {
      en: "P9. External queue for third-party jobs: when submitting or tracking jobs on external clusters, cloud evaluators, or third-party schedulers (such as Inspire, Slurm, Kubernetes, or custom scripts), register them through ARK's external queue using `ark_queue_watch_external` (or `POST /api/agent/v1/queue/jobs/watch`, or `POST /api/agent/v1/queue/jobs` with `\"execution_mode\": \"external_watch\"`). Include `\"session\": \"$ARK_SESSION_ID\"` when ARK launched this session, keep `enable_callback: true`, and pass `timeout_minutes: 0` (no short timeout, up to 7 days / 10080 minutes) so the single-job `cbsec_*` webhook callback (`POST /api/callbacks/queue/<job_id>`) remains valid until terminal state or explicit unwatch. Do not expose `$ARKT` to external scripts, and do not poll in sleep loops.",
      zh: "P9. 第三方任务优先走 ARK 外部队列：提交或托管外部集群、云端评测或第三方调度器任务（如 Inspire、Slurm、Kubernetes 或自定义长时脚本）时，优先通过 `ark_queue_watch_external`（或 `POST /api/agent/v1/queue/jobs/watch`，或在 `POST /api/agent/v1/queue/jobs` 中传 `\"execution_mode\": \"external_watch\"`）登记到 ARK 外部队列。ARK 启动的会话附带 `\"session\": \"$ARK_SESSION_ID\"`，保持 `enable_callback: true` 并传 `timeout_minutes: 0`（不设短超时，最长 7 天 / 10080 分钟），确保单任务 `cbsec_*` 回调（`POST /api/callbacks/queue/<job_id>`）持续有效直到终态或显式取消托管（`unwatch_only: true`）。不要把 `$ARKT` 暴露给外部脚本，也不要用 sleep 循环轮询。",
    },
    {
      en: "SELF-CHECK before every reply to me: is everything I must look at in review or an open decision (every question you wait on included, with its uid in your last message), and does every hand-off to review carry an anchored review_note? Is progress in the task body? Is every new unit linked to its task? Is no finished work left active? Is every task-related file in the folder of its task (or of its node, with no task above) or in the repo, with its absolute path and device written in ARK, and is nothing a task needs left only in the session workspace or the OS temp dir? Did you check updates? Did you follow the preference rules P1-P9?",
      zh: "回复我之前自检：需要我看的东西是否都在 review 或未完成的决定节点里（包括你在等我回答的每个问题，并在最后一条消息里列出其 uid），每次交付审阅是否都附了带锚点的 review_note？进展是否写在任务正文里？每个新节点是否都关联到了它的任务？是否没有已完成的工作停留在 active？与任务相关的每个文件是否都在它所属任务的文件夹（上面没有任务时是节点自己的文件夹）或代码仓库里，并在 ARK 里写了绝对路径并注明设备？任务之后要用的东西是否没有只留在会话工作区或系统临时目录里？是否查看过 updates？是否遵守了偏好规则 P1-P9？",
    },
  ],
};

// "ARK & dependency config": the machine-level setup an external agent
// runs on the machine ARK runs on (D-0041, D-0042).  It checks and fixes
// what GET /api/agent/v1/setup/status reports.  It carries its own first
// line, the project line, the token lines and its steps, but no core rules
// and no session block: it records no work in the project.  It is not in
// the prompt library: Home shows it only to the people who run ARK (local
// mode, organization admins and owners) and only while the check reports
// something not ready; Settings › Overview copies it too.  arkConfigEntry()
// names it for local or server mode.
export const ARK_CONFIG_PROMPT = {
  id: "ark-config",
  icon: "monitor",
  rules: false,
  session: false,
  title: { en: "ARK & dependency config", zh: "ARK 与依赖配置" },
  titleServer: { en: "ARK server & dependency config", zh: "ARK 服务器与依赖配置" },
  when: { en: "Once, when ARK is first installed", zh: "ARK 首次安装时配置一次" },
  whenServer: { en: "Once, when the main server is first installed", zh: "主服务器首次安装时配置一次" },
  desc: {
    en: "The agent checks the agent CLIs, sign-ins, network, Global Assistant API and updates, and fixes what it can.",
    zh: "智能体检查智能体 CLI、登录状态、网络、全局助手 API 和更新，并修复可自行处理的问题。",
  },
  head: [
    {
      en: "You are setting up ARK on this machine. ARK is my research project system; you talk to it through its agent API.",
      zh: "你要在这台机器上把 ARK 配置好。ARK 是我的研究项目系统；你通过它的智能体 API 与它交互。",
    },
  ],
  headServer: [
    {
      en: "You are setting up the ARK server and its dependencies on the machine it runs on. ARK is my research project system; you talk to it through its agent API.",
      zh: "你要在 ARK 服务器所在的机器上配置好 ARK 服务器及其依赖。ARK 是我的研究项目系统；你通过它的智能体 API 与它交互。",
    },
  ],
  sections: {
    main: [
      {
        en: "TASK: check and fix this machine's ARK setup. GET {{url}}/api/agent/v1/setup/status (same Authorization and X-ARK-Project headers) returns checks [{id, label, ok, level, state, detail, fix, fix_by}] for the machine the ARK server runs on, ready (all required checks pass) and not_ready (the ids still failing). If you do not run on that machine, change nothing: report the checks and stop.",
        zh: "任务：检查并修好这台机器的 ARK 配置。GET {{url}}/api/agent/v1/setup/status（使用相同的 Authorization 和 X-ARK-Project 请求头）返回 ARK 服务器所在机器的检查项 checks [{id, label, ok, level, state, detail, fix, fix_by}]、ready（所有必需项都通过）和 not_ready（仍未通过的 id）。如果你不在那台机器上运行，不要做任何修改：报告检查结果后停止。",
      },
      {
        en: "1. Go through the failing checks in this order: agent_cli and cli.* (agent CLIs installed and signed in), tool.* (git, node, ssh, rg, ffmpeg), network (proxy), updates, assistant_key (Global Assistant API). Checks with ok: true need nothing. Checks with level: \"optional\" matter only if I use that feature (except assistant_key, which powers ARK's built-in Assistant and scheduled tasks); ask before you install anything for them.",
        zh: "1. 按这个顺序处理未通过的检查项：agent_cli 和 cli.*（智能体 CLI 已安装并已登录）、tool.*（git、node、ssh、rg、ffmpeg）、network（代理）、updates、assistant_key（全局助手 API）。ok: true 的项不用管。level: \"optional\" 的项只在我用到相应功能时才重要（assistant_key 除外，它负责驱动 ARK 内置助手与定时任务）；为它们安装任何东西之前先问我。",
      },
      {
        en: "2. Before you change anything, list the failing checks with fix_by: \"agent\" and the exact commands you plan to run (official installers or the system package manager), and wait for my go-ahead. Then run them one at a time.",
        zh: "2. 修改任何东西之前，列出 fix_by: \"agent\" 的未通过项以及你打算运行的确切命令（官方安装程序或系统包管理器），等我同意。然后逐条运行。",
      },
      {
        en: "3. Checks with fix_by: \"person\" need me: CLI sign-ins (you start the CLI's login, I finish it in the browser), the proxy in the ARK app window (Settings › Proxy), an update, and the Global Assistant API (assistant_key). For assistant_key, check the current status via GET /api/agent/v1/setup/status (and on this host you may inspect GET /api/server/settings or $ARK_PRIVATE_DIR/assistant.json), then guide me to configure the Global Assistant API (provider base URL, model, and API key) in ARK (Settings › Server › Global Assistant, then Test and Save — or Settings › Personal › My coding agents › My Assistant for a personal override) or locally on this server host, and re-check with GET /api/agent/v1/setup/status?refresh=1 until assistant_key has ok: true. For each item, tell me in one line what to do and where, then wait. Never ask me to paste a key or password into this chat, and never write keys into files, units or prompts.",
        zh: "3. fix_by: \"person\" 的项需要我来做：CLI 登录（你启动 CLI 的登录流程，我在浏览器里完成）、ARK 应用窗口里的代理（设置 › 代理）、更新，以及全局助手 API（assistant_key）。对于 assistant_key，先通过 GET /api/agent/v1/setup/status 查看当前状态（在本机也可以检查 GET /api/server/settings 或 $ARK_PRIVATE_DIR/assistant.json），再指导我配置全局助手 API（服务商接口地址、模型与 API 密钥）：在 ARK 界面（设置 › 服务端 › 全局助手，点击测试并保存；或个人覆盖在 设置 › 个人 › 我的编码智能体 › 我的助手）或在本服务器本地完成配置，之后用 GET /api/agent/v1/setup/status?refresh=1 重新检查直到 assistant_key 变为 ok: true。每一项用一句话告诉我做什么、在哪里做，然后等待。绝不要让我把密钥或密码贴进这个对话，也绝不要把密钥写进文件、节点或提示词。",
      },
      {
        en: "4. After each fix, GET /api/agent/v1/setup/status?refresh=1 (it probes the agent CLIs again) and confirm that the check now has ok: true. A CLI installed while ARK runs may appear only after ARK restarts, because ARK uses the PATH of its own process: say so instead of retrying. A check that still fails after two attempts goes into the summary with what you tried.",
        zh: "4. 每修好一项，GET /api/agent/v1/setup/status?refresh=1（会重新探测智能体 CLI），确认该项变为 ok: true。ARK 运行期间安装的 CLI 可能要等 ARK 重启后才出现，因为 ARK 使用它自己进程的 PATH：遇到这种情况直接说明，不要反复重试。尝试两次仍未通过的项写进总结，并说明你试过什么。",
      },
      {
        en: "5. project_setup belongs to this project, not to the machine: leave it to the Home prompt \"Set up this project\". Do not open ARK to the network (public address, LAN, tunnel), change other projects or edit ARK's data folder. Create no units.",
        zh: "5. project_setup 属于本项目而不是这台机器：留给首页的“配置此项目”提示词处理。不要把 ARK 暴露到网络上（公网地址、局域网、隧道），不要改动其他项目，也不要编辑 ARK 的数据目录。不要创建任何节点。",
      },
      {
        en: "END: GET /api/agent/v1/setup/status once more and give me a short summary: what you fixed; then every id still in not_ready and every failing optional check, each in one line: what is missing, the next step and who does it (you or me). Say whether ready is true.",
        zh: "最后：再 GET /api/agent/v1/setup/status 一次，给我一份简短总结：你修好了什么；然后列出 not_ready 中仍然存在的每个 id 以及每个未通过的可选项，每项一句：缺什么、下一步、由谁来做（你还是我）。说明 ready 是否为 true。",
      },
    ],
  },
};

/** The ARK config prompt named for "local" or "server" mode. */
export function arkConfigEntry(mode = "local") {
  if (mode !== "server") return ARK_CONFIG_PROMPT;
  return { ...ARK_CONFIG_PROMPT, title: ARK_CONFIG_PROMPT.titleServer, when: ARK_CONFIG_PROMPT.whenServer, head: ARK_CONFIG_PROMPT.headServer };
}

// The Home starter prompts (pinned by default): the project setup and the
// research team.  Each renders its first lines and the token lines, then
// (unless it opts out) the core rules, its own sections in order and the
// session block.
export const STARTER_PROMPTS = [
  {
    id: "setup",
    icon: "settings",
    title: { en: "Set up this project", zh: "配置此项目" },
    when: { en: "Once per project and device", zh: "每个项目、每个设备一次" },
    desc: {
      en: "The agent discovers repos, paths and servers—including initializing or importing an existing non-ARK project—and proposes a draft for your one-click approval.",
      zh: "智能体探测仓库、路径和服务器（支持从现有第三方工程初始化导入），生成草案后由你一键审批确认。",
    },
    sections: {
      setup: [
        {
          en: "FIRST: set up this ARK project with ARK's setup skill (GET /api/agent/v1/skills/setup). Several members may run setup; add my resources and machine paths to the shared register and keep everyone else's.",
          zh: "第一步：用 ARK 的 setup 技能（GET /api/agent/v1/skills/setup）完成本 ARK 项目的配置。可能有多位成员运行配置；把我的资源和机器路径加入共享资源清单，并保留其他人登记的内容。",
        },
        {
          en: "1. GET /api/agent/v1/setup (send \"X-ARK-Host: <this device's id>\", see the device id in the core rules). Read resources, policies.effective and readiness.needs_location. Setup is per person and per device: if the project layer and my layer are already confirmed and nothing changed, only register this device: for each key in readiness.needs_location ask me for its path on this device and add it with POST /api/agent/v1/setup/location (this keeps every confirmation), then report and go to NEXT. A recorded path is not proof of access: verify it before use. For resources in known_but_inaccessible, ask their contributor instead of recreating them.",
          zh: "1. GET /api/agent/v1/setup（发送 \"X-ARK-Host: <本设备 ID>\"，设备 ID 的算法见核心规则）。读取 resources、policies.effective 和 readiness.needs_location。配置按人、按设备进行：如果项目层和我的个人层都已确认且没有变化，只需登记本设备：readiness.needs_location 中的每一项，问我它在本设备上的路径，用 POST /api/agent/v1/setup/location 添加（不会影响任何确认），然后告诉我并进入“接下来”。已登记的路径不代表你能访问：使用前先验证。known_but_inaccessible 中的资源，去问登记它的成员，不要重新创建。",
        },
        {
          en: "2. Before asking me anything, POST /api/agent/v1/setup/discover with the paths I gave (or paths: [] if none). Then ask only about missing, conflicting or changed details, one question at a time—starting by asking whether I want to initialize from an existing non-ARK project / third-party repository or task folder (and which path to start from), followed by scope, code, team, compute, commands and authority. I may answer, point you at a file or folder, say \"don't know\" (record an unknown and what it blocks) or say \"skip\" (add the area to profile.skipped). Do not crawl my disk or modify the third-party repo; use only the paths I give you.",
          zh: "2. 向我提问之前，先用我给出的路径调用 POST /api/agent/v1/setup/discover（如果没有，用 paths: []）。然后只就缺失、冲突或有变化的细节提问，每次只问一个——先询问我是否希望从现有第三方工程（非 ARK 代码库或任务目录）开始初始化接入（以及从哪个工程路径开始），再依次补齐 scope、code、team、compute、commands、authority。我可以直接回答、给你指一个文件或文件夹、说“不知道”（记为未知项，并注明它阻塞了什么），或说“跳过”（把该方面加入 profile.skipped）。不要遍历我的磁盘或修改原第三方仓库；只使用我给你的路径。",
        },
        {
          en: "3. POST /api/agent/v1/setup/draft with {resources: [...], propose: true} for my layer; drafts merge by ID. Project-wide objective and policies use {layer: \"project\", profile: {...}, propose: true}. Add this machine's location to an existing resource with POST /api/agent/v1/setup/location. propose: true sends every changed layer in one call; do not propose layer by layer. Never delete another member's records.",
          zh: "3. 对我的个人层，POST /api/agent/v1/setup/draft，请求体为 {resources: [...], propose: true}；草稿按 ID 合并。项目级的目标和策略使用 {layer: \"project\", profile: {...}, propose: true}。给已有资源添加本机位置用 POST /api/agent/v1/setup/location。propose: true 会在一次调用中提交所有有改动的层；不要逐层提交。绝不要删除其他成员的记录。",
        },
        {
          en: "4. Show me the summaries and the digests listed in pending, then wait while I confirm them in ARK (Home → Review changes; one Confirm covers the project layer and my layer). Only a human confirms: never confirm yourself and do not continue until I have confirmed. A project admin confirms the project layer.",
          zh: "4. 向我展示摘要和 pending 中列出的 digest，然后等待我在 ARK 中确认（首页 → 查看更改；一次确认同时覆盖项目层和我的个人层）。只有人能确认：绝不要自己确认，在我确认之前不要继续。项目层由项目管理员确认。",
        },
        {
          en: "5. After I confirm, POST /api/agent/v1/setup/verify, then tell me what failed and how to fix it, what is now allowed or blocked, and which resources still need a location on this machine.",
          zh: "5. 我确认之后，POST /api/agent/v1/setup/verify，然后告诉我哪些检查失败、如何修复，现在哪些操作被允许或被阻止，以及哪些资源仍需要登记本机位置。",
        },
        {
          en: "During setup, do not probe GPU servers, run project commands or change repositories. Setup is recorded in the setup register only: create no units (no task, decision or result) during setup; the core rules apply from the first task after setup.",
          zh: "配置期间不要探测 GPU 服务器、不要运行项目命令，也不要修改仓库。配置只记录在配置资源清单中：配置期间不要创建任何节点（任务、决定或结果都不要）；核心规则从配置之后的第一个任务开始适用。",
        },
      ],
      next: [
        {
          en: "NEXT: in a few lines, explain to me how to use ARK for developing and managing this project: ARK keeps the plan, tasks, evidence and decisions (Home, Research, Map, Execute); you do the work and record it under the core rules; in a new session, the Home prompt \"Start / continue research team\" loads this context again. Then offer me these options, each with the example request I can say, and wait for my choice:",
          zh: "接下来：用几句话向我说明如何用 ARK 开发和管理这个项目：ARK 保存计划、任务、证据和决定（首页、研究、地图、执行）；你负责干活，并按核心规则记录；在新会话中，首页的“启动 / 继续研究团队”提示词会重新加载这些上下文。然后把下面这些选项连同我可以说的示例请求一起给我，等我选择：",
        },
        {
          en: "- \"Plan this idea: <idea, paper or link>\": research question, 1–3 testable claims with what would settle each, and the first tasks for each claim, laid out as the planning graph of G1 (the full plan in the plan task's body).",
          zh: "- “规划这个想法：<想法、论文或链接>”：研究问题、1–3 个可检验的论断以及什么能判定每个论断、每个论断最初的任务，按 G1 的规划图建成节点（完整计划写在计划任务的正文里）。",
        },
        {
          en: "- \"Start a research team on <objective>\": follow the agent-team skill (GET /api/agent/v1/skills/agent-team): bounded tasks with an owner, an independent reviewer and a measurable outcome, work in .worktrees/<TASK-ID>, gates cheapest-first.",
          zh: "- “就 <研究目标> 启动研究团队”：按 agent-team 技能（GET /api/agent/v1/skills/agent-team）执行：边界明确的任务，各有负责人、独立评审者和可衡量的结果，在 .worktrees/<TASK-ID> 中工作，关卡按成本从低到高运行。",
        },
        {
          en: "- \"Give me a status check\": under 15 lines on what is running, blocked or waiting for me, which external jobs are live (verified read-only), what changed since the last report and the next 3 actions; change nothing.",
          zh: "- “检查一下项目状态”：用不超过 15 行说明什么正在运行、什么受阻或在等我处理、哪些外部作业仍在运行（以只读方式核实）、自上次汇报以来的变化以及接下来 3 个行动；不做任何修改。",
        },
        {
          en: "- \"Record what we just did\": turn the work in this conversation into task updates, comments, evidence and links in ARK.",
          zh: "- “把我们刚才做的记录下来”：把这次对话中完成的工作整理成 ARK 中的任务更新、评论、证据和关联。",
        },
        {
          en: "- \"Import my existing task folder <path>\": inspect the existing non-ARK project or task folder read-only, register it as a repo/task_space resource, and propose a mapping to turn its milestones, docs or tasks into initial ARK units; show me the mapping for approval before writing.",
          zh: "- “导入我现有的任务目录 <路径>”：只读扫描现有非 ARK 第三方工程或任务目录，登记为 repo/task_space 资源，并整理其中里程碑、文档或待办的导入映射；写入节点之前先把对应关系发给我审批确认。",
        },
      ],
    },
  },
  {
    id: "team",
    icon: "tasks",
    title: { en: "Start / continue research team", zh: "启动 / 继续研究团队" },
    when: { en: "At the start of each agent session", zh: "每个智能体会话开始时" },
    desc: { en: "The agent loads the project context and coordinates the work.", zh: "智能体加载项目上下文并协调工作。" },
    sections: {
      context: [
        {
          en: "NOW: this is a new session on an existing ARK project. Load the current research context before doing anything else:",
          zh: "现在：这是在已有 ARK 项目上开始的新会话。做任何事之前，先加载当前的研究上下文：",
        },
        {
          en: "1. GET /api/agent/v1/context: the objective, open and blocked tasks, recent activity and decisions.",
          zh: "1. GET /api/agent/v1/context：研究目标、未完成和受阻的任务、最近的动态和决定。",
        },
        {
          en: "2. GET /api/agent/v1/setup with X-ARK-Host: <this device's id> (see the core rules): the confirmed setup profile (repositories, commands, policies.effective, readiness). If setup is not confirmed (readiness.ready is false), tell me what is missing and suggest the Home prompt \"Set up this project\"; do not start task work.",
          zh: "2. 带上 X-ARK-Host: <本设备 ID>（见核心规则）调用 GET /api/agent/v1/setup：已确认的配置档案（仓库、命令、policies.effective、readiness）。如果配置尚未确认（readiness.ready 为 false），告诉我缺什么，并建议我使用首页的“配置此项目”提示词；不要开始任务工作。",
        },
        {
          en: "3. Read the active, open and blocked tasks and the units they link to (GET /api/agent/v1/units/<ID>), with their latest comments (GET /api/agent/v1/units/<ID>/comments).",
          zh: "3. 阅读进行中、未完成和受阻的任务及其关联的节点（GET /api/agent/v1/units/<ID>），以及它们最新的评论（GET /api/agent/v1/units/<ID>/comments）。",
        },
        {
          en: "4. GET /api/agent/v1/skills/agent-team: the agent-team skill you coordinate with.",
          zh: "4. GET /api/agent/v1/skills/agent-team：你用来协调团队的 agent-team 技能。",
        },
        {
          en: "5. Summarise for me, in under 15 lines, where the project stands: objective, what is running, what is blocked or waiting for me, what changed recently and which decisions are open. Verify external jobs read-only; don't trust old notes. Change nothing yet.",
          zh: "5. 用不超过 15 行向我总结项目现状：研究目标、什么正在运行、什么受阻或在等我处理、最近有什么变化、哪些决定尚未做出。以只读方式核实外部作业，不要相信旧记录。暂时不要做任何修改。",
        },
      ],
      options: [
        {
          en: "THEN: tell me what I can do now, each option with the example request I can say, and wait for my choice:",
          zh: "然后：告诉我现在可以做什么，每个选项附上我可以说的示例请求，并等我选择：",
        },
        {
          en: "- \"Start a research team on <objective>\": bounded tasks, each with an owner, an independent reviewer and a measurable outcome; spawn parallel sub-agents (or ARK child sessions via POST /api/agent-sessions for long workstreams) across independent or backlogged tasks instead of working serially; validate the manifests with POST /api/skills/agent-team/tasks using create: false, then create: true for the agreed tasks (same Authorization and X-ARK-Project headers); work in .worktrees/<TASK-ID>; run the gates cheapest-first.",
          zh: "- “就 <研究目标> 启动研究团队”：边界明确的任务，各有负责人、独立评审者和可衡量的结果；对彼此独立或积压的任务并行启动子代理（长时工作流可用 POST /api/agent-sessions 启动 ARK 子会话），避免单线程串行执行；先用 POST /api/skills/agent-team/tasks 并设 create: false 校验任务清单，再对商定的任务使用 create: true（使用相同的 Authorization 和 X-ARK-Project 请求头）；在 .worktrees/<TASK-ID> 中工作；关卡按成本从低到高运行。",
        },
        {
          en: "- \"Continue <task ID>\": read the task, its comments and evidence, then resume from its last recorded next step.",
          zh: "- “继续 <任务 ID>”：阅读该任务、它的评论和证据，然后从最后记录的下一步继续。",
        },
        {
          en: "- \"Plan this idea: <idea, paper or link>\": research question, 1–3 testable claims with what would settle each, and the first tasks for each claim, laid out as the planning graph of G1 (the full plan in the plan task's body).",
          zh: "- “规划这个想法：<想法、论文或链接>”：研究问题、1–3 个可检验的论断以及什么能判定每个论断、每个论断最初的任务，按 G1 的规划图建成节点（完整计划写在计划任务的正文里）。",
        },
        {
          en: "- \"Give me a status check\": refresh the summary above; change nothing.",
          zh: "- “检查一下项目状态”：刷新上面的总结；不做任何修改。",
        },
        {
          en: "- \"Review the results of <task ID>\": as an independent reviewer, check its evidence against its measurable outcome and record the verdict as a comment.",
          zh: "- “评审 <任务 ID> 的结果”：以独立评审者的身份，对照可衡量的结果检查它的证据，并把结论记录为评论。",
        },
        {
          en: "If I choose \"Start a research team\", act as the coordinator, follow the agent-team skill, and dispatch parallel sub-agents across independent or backlogged tasks instead of working serially in a single thread; if team execution is unavailable here, say so instead of pretending workers are running. For the other options, work under the core rules without agent-team manifests or briefs, and still spawn native sub-agents in parallel whenever multiple independent subtasks can run concurrently (waiting for their results before ending the turn, C13).",
          zh: "如果我选择“启动研究团队”，由你担任协调者，按 agent-team 技能执行，并对独立或积压的任务并行派发子代理，避免单线程串行处理；如果这里无法以团队方式执行，直接说明，不要假装 worker 正在运行。其他选项按核心规则执行，不使用 agent-team 任务清单或 brief；当存在多个可并发执行的独立子任务时，依然优先并行启动原生子代理（结束本轮前等待它们的结果，C13）。",
        },
      ],
    },
  },
];

// More prompts (Home → More prompts): built-in prompts for common jobs.
// Each is short; the shared intro, token, docs and core rules come first
// as in the two starter prompts.  {{unit}} is a unit chosen at copy time.
export const LIBRARY_PROMPTS = [
  {
    id: "quick-start",
    icon: "sparkles",
    title: { en: "Quick start (skip setup)", zh: "跳过配置，快速开始" },
    desc: {
      en: "Connect your agent right away and ask what to work on—no setup required first.",
      zh: "立即连上智能体并询问要做什么，无需先完成环境配置。",
    },
    sections: {
      main: [
        {
          en: "QUICK START: I skipped initial project setup to try ARK right away. Do NOT block or stall because setup is unconfirmed (readiness.ready may be false)—we can run project setup later whenever we need repo or task-space paths.",
          zh: "快速开始：我跳过了初始项目配置，想直接开始体验 ARK。不要因为配置尚未确认（readiness.ready 可能为 false）而阻塞或停下——需要代码仓或任务目录路径时我们随时再补配。",
        },
        {
          en: "1. Connect now: call GET {{url}}/api/agent/v1/whoami and GET {{url}}/api/agent/v1/context (with Authorization and X-ARK-Project: {{project_id}}) to verify the connection and see this project.",
          zh: "1. 立即连接：调用 GET {{url}}/api/agent/v1/whoami 和 GET {{url}}/api/agent/v1/context（携带 Authorization 和 X-ARK-Project: {{project_id}}）确认连通并查看本项目。",
        },
        {
          en: "2. Introduce yourself in 2–3 short lines: confirm you are connected to ARK project \"{{project_name}}\" and briefly explain that you can plan ideas, track tasks, record experiments and decisions in ARK, or help set up repos later.",
          zh: "2. 用 2–3 句简短自我介绍：确认已连上 ARK 项目“{{project_name}}”，并简单说明你可以帮我规划想法、追踪任务、在 ARK 中记录实验和决定，或后续再配置代码仓。",
        },
        {
          en: "3. Immediately ask me what I want to work on right now, and offer 3 light examples I can reply with:",
          zh: "3. 立刻问我现在想做什么，并给出 3 个轻量示例供我直接回复：",
        },
        {
          en: "- \"Plan an idea: <topic or problem>\" (break it into a question, claims and tasks in ARK).",
          zh: "- “规划一个想法：<主题或问题>”（在 ARK 中拆成问题、论断与任务）。",
        },
        {
          en: "- \"Create a task for <goal>\" or \"Help me connect my local folder <path> later\" (setup stays optional until needed).",
          zh: "- “为 <目标> 新建一个任务”或“稍后帮我接入本地目录 <路径>”（环境配置可按需再做）。",
        },
      ],
    },
  },
  {
    id: "organize",
    icon: "layers",
    title: { en: "Organize or move project content", zh: "整理 / 迁移项目内容" },
    desc: { en: "Restructure, merge or move units: inspect, plan, approval, apply, report.", zh: "重组、合并或迁移节点：检查、计划、批准、执行、汇报。" },
    sections: {
      main: [
        {
          en: "TASK: organize or move this project's content as I describe below. First GET /api/agent/v1/docs/agents/project-content.md and follow it.",
          zh: "任务：按我下面的描述整理或迁移本项目的内容。先 GET /api/agent/v1/docs/agents/project-content.md 并照它执行。",
        },
        {
          en: "1. Inspect: read the units, links and media involved, read only, and tell me what you found.",
          zh: "1. 检查：以只读方式阅读涉及的节点、关联和媒体，告诉我你发现了什么。",
        },
        {
          en: "2. Plan: write every move, merge, rename and deletion into one task unit with status review and an anchored review_note, then wait for my approval.",
          zh: "2. 计划：把每一项移动、合并、重命名和删除写进一个任务节点，设为 review 并附有锚点的 review_note，然后等我批准。",
        },
        {
          en: "3. Apply: only what I approved, in small steps, each recorded as a dated progress line.",
          zh: "3. 执行：只做我批准的部分，分小步进行，每一步都记成一行带日期的进展。",
        },
        {
          en: "4. Report: what changed, what was skipped and why; set the task to review with an anchored review_note.",
          zh: "4. 汇报：改了什么、跳过了什么以及原因；把任务设为 review 并附有锚点的 review_note。",
        },
        { en: "What I want: <describe it>", zh: "我想要：<描述>" },
      ],
    },
  },
  {
    id: "review-backlog",
    icon: "inbox",
    title: { en: "Sort the review backlog", zh: "审阅积压整理" },
    desc: { en: "Group deliveries, write anchored review notes, point out stale reviews.", zh: "按交付分组，写有锚点的审阅说明，指出过时的审阅。" },
    sections: {
      main: [
        {
          en: "TASK: sort what waits for me in Needs you. GET /api/agent/v1/units?statuses=review (the units in review), the open review groups (GET /api/agent/v1/reviews) and each unit's review round (GET /api/agent/v1/units/<ID>/review).",
          zh: "任务：整理“待你处理”里等我的内容。GET /api/agent/v1/units?statuses=review（处于 review 的节点）、未关闭的审阅组（GET /api/agent/v1/reviews），以及每个节点的审阅轮次（GET /api/agent/v1/units/<ID>/review）。",
        },
        {
          en: "1. Put units that belong to one delivery into one review group (POST /api/agent/v1/reviews); never a group of one.",
          zh: "1. 属于同一次交付的节点放进一个审阅组（POST /api/agent/v1/reviews）；绝不建只有一个成员的组。",
        },
        {
          en: "2. Give every unit or group in review an anchored review_note: one to three lines, what to look at and what changed.",
          zh: "2. 给每个处于 review 的节点或审阅组写有锚点的 review_note：1–3 行，看什么、改了什么。",
        },
        {
          en: "3. Point out stale reviews (unchanged for 14 days, or replaced by newer work) and ask me before you take anything out of review; never set a review unit to done.",
          zh: "3. 指出过时的审阅（14 天没有变化，或已被更新的工作取代），把任何东西移出 review 之前先问我；绝不要把 review 节点设为 done。",
        },
        { en: "4. Report the new order in under 10 lines.", zh: "4. 用不超过 10 行汇报整理后的顺序。" },
      ],
    },
  },
  {
    id: "continue",
    icon: "play",
    unit: true,
    title: { en: "Continue a task", zh: "继续某个任务" },
    desc: { en: "Pick up one task from its last recorded step.", zh: "从任务最后记录的一步继续。" },
    sections: {
      main: [
        {
          en: "TASK: continue {{unit}}. GET /api/agent/v1/units/{{unit}} and GET /api/agent/v1/units/{{unit}}/comments; read its last progress line, its linked results and open decisions, and its `branch:` tags (new units for this task carry them).",
          zh: "任务：继续 {{unit}}。GET /api/agent/v1/units/{{unit}} 和 GET /api/agent/v1/units/{{unit}}/comments；阅读它最后一行进展、关联的结果和未完成的决定，以及它的 `branch:` 标签（为这个任务新建的节点都要带上）。",
        },
        {
          en: "1. Tell me in under 8 lines where it stands and the next step it recorded; check read only that its running jobs are still alive.",
          zh: "1. 用不超过 8 行告诉我它的现状和记录的下一步；以只读方式确认它的运行中作业仍然存活。",
        },
        {
          en: "2. Answer and resolve open comments, then resume from that next step under the core rules. If the plan has to change, update the task body and ask me first.",
          zh: "2. 回复并解决未处理的评论，然后按核心规则从那一步继续。如果计划需要改变，先更新任务正文并问我。",
        },
      ],
    },
  },
  {
    id: "plan-idea",
    icon: "bulb",
    title: { en: "Plan an idea", zh: "规划想法" },
    desc: { en: "Turn an idea into a task plan and wait for approval.", zh: "把一个想法变成任务计划，并等待批准。" },
    sections: {
      main: [
        { en: "TASK: plan this idea: <idea, paper or link>.", zh: "任务：规划这个想法：<想法、论文或链接>。" },
        {
          en: "Lay the plan out as the planning graph of G1: research question, 1–3 testable claims with what would settle each, and the first tasks for each claim; the plan task's body holds the full plan with its evaluation protocol and decision gates. Link the plan task derived_from the idea's unit if there is one.",
          zh: "按 G1 的规划图建成节点：研究问题、1–3 个可检验的论断以及什么能判定每个论断、每个论断最初的任务；完整计划连同评估协议和决策关卡写在计划任务的正文里。如果这个想法已有节点，计划任务用 derived_from 关联到它。",
        },
        {
          en: "Set the task to review with an anchored review_note and wait for my approval; run nothing before I approve.",
          zh: "把任务设为 review 并附有锚点的 review_note，等我批准；批准之前不要运行任何东西。",
        },
      ],
    },
  },
  {
    id: "status",
    icon: "eye",
    title: { en: "Check the project status", zh: "检查项目状态" },
    desc: { en: "A read-only summary: what runs, what is blocked, what waits for you.", zh: "只读总结：什么在运行、什么受阻、什么在等你。" },
    sections: {
      main: [
        { en: "TASK: a read-only status check; change nothing in ARK or on disk.", zh: "任务：只读的状态检查；不修改 ARK 或磁盘上的任何东西。" },
        {
          en: "GET /api/agent/v1/context, the active, blocked and review units and the open decisions; verify external jobs read only, do not trust old notes.",
          zh: "GET /api/agent/v1/context，以及进行中、受阻和 review 的节点和未完成的决定；以只读方式核实外部作业，不要相信旧记录。",
        },
        {
          en: "Tell me in under 15 lines what runs, what is blocked or waits for me, what changed since the last report and the next 3 actions.",
          zh: "用不超过 15 行告诉我：什么在运行、什么受阻或在等我、自上次汇报以来的变化，以及接下来 3 个行动。",
        },
      ],
    },
  },
  {
    id: "resume",
    icon: "refresh",
    title: { en: "Resume interrupted work", zh: "接手已有会话 / 恢复中断工作" },
    desc: { en: "Pick up what an earlier session left unfinished.", zh: "接手之前的会话没有完成的工作。" },
    sections: {
      main: [
        {
          en: "TASK: pick up work that an earlier session left unfinished (it stopped, crashed or ran out of context).",
          zh: "任务：接手之前的会话没有完成的工作（它停止了、崩溃了或上下文用完了）。",
        },
        {
          en: "1. GET /api/agent/v1/updates and GET /api/agent/v1/context; find the active tasks and their last progress lines. If I give you an ARK session id, GET /api/agent/v1/sessions/<id> for that session's context.",
          zh: "1. GET /api/agent/v1/updates 和 GET /api/agent/v1/context；找到进行中的任务和它们最后一行进展。如果我给你一个 ARK 会话 ID，用 GET /api/agent/v1/sessions/<id> 读取那个会话的上下文。",
        },
        {
          en: "2. Compare what really happened (files, commits, running jobs; read only) with the last recorded step, and write a dated progress line that says where you resume.",
          zh: "2. 对照最后记录的一步，核实实际发生了什么（文件、提交、运行中的作业；只读），并写一行带日期的进展，说明你从哪里继续。",
        },
        {
          en: "3. Tell me what you found and what you will do next; if anything is unclear, wait for my answer before you continue.",
          zh: "3. 告诉我你发现了什么、接下来要做什么；有任何不清楚的地方，等我回答之后再继续。",
        },
      ],
    },
  },
  {
    id: "device-setup",
    icon: "monitor",
    title: { en: "Set up this device", zh: "配置本设备" },
    desc: { en: "Register this device's paths and start the watcher.", zh: "登记本设备的路径并启动监听。" },
    sections: {
      main: [
        { en: "TASK: set up this device for this project; the project setup is already confirmed.", zh: "任务：为本项目配置这台设备；项目的配置已经确认。" },
        {
          en: "1. Work out this device's id (see the core rules) and GET /api/agent/v1/setup with X-ARK-Host: <this device's id>.",
          zh: "1. 算出本设备 ID（见核心规则），带上 X-ARK-Host: <本设备 ID> 调用 GET /api/agent/v1/setup。",
        },
        {
          en: "2. For each key in readiness.needs_location ask me for its path here, check that it exists, and add it with POST /api/agent/v1/setup/location.",
          zh: "2. readiness.needs_location 中的每一项，问我它在这台设备上的路径，确认路径存在，再用 POST /api/agent/v1/setup/location 添加。",
        },
        {
          en: "3. Save the token file and start the watcher as the core rules say (no watcher if ARK_WAKE=ark); then POST /api/agent/v1/setup/verify and tell me what is ready and what is still missing. Create no units while you do this.",
          zh: "3. 按核心规则保存令牌文件并启动监听（如果 ARK_WAKE=ark 则不启动）；然后 POST /api/agent/v1/setup/verify，告诉我哪些已就绪、哪些还缺。期间不要创建任何节点。",
        },
      ],
    },
  },
  {
    id: "add-prompt",
    icon: "plus",
    title: { en: "Add a custom prompt", zh: "添加自定义提示词" },
    desc: { en: "Your agent writes a new prompt with you and saves it to this library.", zh: "让智能体和你一起写一个新提示词，并保存到提示词库。" },
    sections: {
      main: [
        {
          en: "TASK: help me write a custom prompt for ARK's prompt library (Home → More prompts).",
          zh: "任务：帮我为 ARK 的提示词库（首页 → 更多提示词）写一个自定义提示词。",
        },
        {
          en: "1. Ask me what the prompt should make an agent do, when I would use it, and whether it is just for me or for the whole project.",
          zh: "1. 问我这个提示词要让智能体做什么、我什么时候会用它，以及它只给我自己用还是给整个项目用。",
        },
        {
          en: "2. Draft it: a title under 80 characters, a one-line description and a body of short numbered steps. The core rules and the project context are added when it is copied, so do not repeat them. Use the placeholders {project}, {unit} and {user} where they help.",
          zh: "2. 起草：不超过 80 个字符的标题、一句话描述，以及由简短编号步骤组成的正文。复制时会自动加上核心规则和项目上下文，不要重复。需要时使用占位符 {project}、{unit} 和 {user}。",
        },
        {
          en: "3. Show me the draft; after I agree, POST /api/agent/v1/prompts {\"title\": \"...\", \"description\": \"...\", \"body\": \"...\"}. It is personal by default; add \"scope\": \"project\" only if I ask for it and I am a project admin. GET /api/agent/v1/prompts lists the prompts; send \"id\" to change one.",
          zh: "3. 把草稿给我看；我同意后，POST /api/agent/v1/prompts {\"title\": \"...\", \"description\": \"...\", \"body\": \"...\"}。默认只属于我个人；只有我要求且我是项目管理员时才加上 \"scope\": \"project\"。GET /api/agent/v1/prompts 列出已有提示词；要修改某一个，带上 \"id\"。",
        },
        {
          en: "4. Tell me it is in Home → More prompts, where I can pin it.",
          zh: "4. 告诉我它已在“首页 → 更多提示词”中，我可以在那里置顶。",
        },
      ],
    },
  },
];

/** Every built-in prompt: the starter prompts first. */
export const BUILTIN_PROMPTS = [...STARTER_PROMPTS, ...LIBRARY_PROMPTS];

/** Pinned on Home until a person chooses otherwise. */
export const DEFAULT_PINS = ["setup", "team"];

// A custom prompt's body follows this line.
export const CUSTOM_HEAD = { en: "TASK ({{title}}):", zh: "任务（{{title}}）：" };

// Placeholders in a custom prompt (single braces, as people write them).
export const CUSTOM_PLACEHOLDERS = ["{project}", "{unit}", "{user}"];

const UNIT_HINT = { en: "<task ID>", zh: "<任务 ID>" };

/** A custom prompt's body with {project}, {unit} and {user} filled; other
 * braces (JSON, unknown names) stay as written. */
export function fillCustomPrompt(body, { project = null, unit = "", user = "", lang = "en" } = {}) {
  const name = project?.name || "ARK project";
  const values = {
    project: project?.id ? `${name} (${project.id})` : name,
    unit: unit || UNIT_HINT[lang] || UNIT_HINT.en,
    user: user || "",
  };
  return String(body || "").replace(/\{(project|unit|user)\}/g, (_, key) => values[key]);
}

export function starterPromptVars(project, { url = "", token = "" } = {}) {
  return {
    url,
    token,
    project_id: project?.id || "",
    project_name: project?.name || "ARK project",
    project_id_part: project?.id ? ` (id ${project.id})` : "",
  };
}

/** The rule lines for one language: the server's composition of this
 * project's and person's rule settings (GET /api/agent-rules `effective`)
 * when given, else ARK's defaults. */
export function ruleLines(rules, lang) {
  const composed = rules?.lines?.[lang];
  if (Array.isArray(composed) && composed.length) return composed.map(String);
  return START_SHARED.rules.map((line) => pickLine(line, lang));
}

/** One library prompt (a built-in entry, or a custom one: {custom: true,
 * title, body}); the core rules come first, the session block last. */
export function libraryPromptText(entry, project, { url = "", token = "", sessionId = "", lang = "en", rules = null,
  unit = "", user = "" } = {}) {
  if (!entry) return "";
  const S = START_SHARED;
  const vars = { ...starterPromptVars(project, { url, token }), unit: unit || UNIT_HINT[lang] || UNIT_HINT.en };
  const head = entry.head ? [...entry.head, S.intro[1]] : S.intro;
  const blocks = [renderLines([...head, ...(token ? S.token : S.noToken), ...(entry.head ? [] : S.docs)], lang, vars)];
  if (entry.rules !== false) blocks.push(ruleLines(rules, lang).join("\n"));
  blocks.push(sessionStartText(entry, project, { lang, unit, user, url, token }));
  if (sessionId && entry.session !== false) {
    blocks.push(sessionPromptBlock({
      sessionId, url, projectId: project?.id || "", lang,
      uploads: Boolean(project?.settings?.sessions?.accept_uploads),
    }));
  }
  return `${blocks.join("\n\n")}\n`;
}

/** The task part of a library prompt (no rules, token or session block):
 * what an ARK-launched session is told to do first (Run dialog "Start";
 * the session block carries the rules and its own token). */
export function sessionStartText(entry, project, { lang = "en", unit = "", user = "", url = "", token = "" } = {}) {
  if (!entry) return "";
  if (entry.custom) {
    return `${fillPrompt(pickLine(CUSTOM_HEAD, lang), { title: entry.title || "" })}\n${fillCustomPrompt(entry.body, { project, unit, user, lang })}`;
  }
  const vars = { ...starterPromptVars(project, { url, token }), unit: unit || UNIT_HINT[lang] || UNIT_HINT.en };
  return Object.values(entry.sections || {}).map((lines) => renderLines(lines, lang, vars)).join("\n\n");
}

/** One Home starter prompt (any built-in id). */
export function starterPromptText(id, project, options = {}) {
  return libraryPromptText(BUILTIN_PROMPTS.find((p) => p.id === id), project, options);
}
