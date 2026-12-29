# ARK Studio 统一术语表与文案规范（GLOSSARY · 唯一权威活文档 v2.0）

> **来源整合**：本文件将此前分散在 **6 处** 的词表与规范收口为**唯一权威文档**：
> `T-0032` / `N-0002`（最早 UI 术语统一） · `F-0201` §3.2（任务空间 vs 会话工作区） · `D-0637` / `T-0814` / `D-0691` / `T-0834`（白话与专有名词偏好） · `T-0568`（黑盒 UX 审计） · `F-0398` v1.0（官网标语与去黑话） · `F-0400`（全仓 `i18n-zh.js` / Android / Go 实测审计）。
>
> **状态**：v2.0 **已获批定稿（`RG-409`、`D-0956`–`D-0959`）**，正式落仓路径 `docs/GLOSSARY.md`。

---

## 一、品牌定位与对外标语 {#slogans}

| 场景 | 中文（统一口径） | English（Canonical） | 来源 |
| --- | --- | --- | --- |
| **品牌全称** | **ARK Studio**（Auto-Research Kit） | **ARK Studio** (Auto-Research Kit) | GitHub README |
| **一句话定位** | 面向研究者与智能体的**研究工作台**——智能体干活，每条结果都能追溯来源。 | The **research workbench** where agents do the work and every result keeps its source. | GitHub README / 原官网 |
| **主标语（短）** | 一人执舵，众智同行 | One researcher. A whole team of agents. | 原官网 `hero.motto` |
| **主标题（Hero）** | 自动研究无缝运行，审批决策直达掌心 | Research on autopilot, decisions in your palm | 原官网 `hero.title` |
| **副标题（Lead）** | 让 Claude Code、Codex、Gemini 等智能体并行写代码、跑实验、调度 GPU；计划、证据与待决事项实时推到电脑和手机，离席也能几秒审批、批注与指挥。 | Agents run code, experiments, and GPU jobs in parallel — streaming plans, evidence, and decisions to your desktop and phone so you can approve, comment, and steer in seconds. | 原官网 `hero.lead` |

---

## 二、核心概念词表（对齐 `T-0032`、`F-0201` 与真实界面） {#core}

> 原则（`T-0032`）：**导航栏名 = 页面标题 = 命令面板名**，全端（Web / Desktop / Android / 官网 / 文档）一致。

| 概念 | 统一中文 | 统一 English | 禁用 / 避免混用 | 状态 |
| --- | --- | --- | --- | --- |
| **产品本身** | **研究工作台** | research workbench | ~~图谱控制面~~、~~研究底座~~、~~编排层~~ | 已定（`F-0398`） |
| **项目** | **项目** | project | ~~工程~~（Web 已回流 71×、Android 45×）、~~工程空间~~ | 已定（`T-0032`） |
| **单条记录** | **节点**（仅 API 文档括号注 `unit`） | node (`unit` in API docs) | ~~单元~~、~~对象~~、~~记录单元~~、~~原语~~ | 已定（`T-0032`/`F-0398`） |
| **任务文件夹集合** | **任务空间** | task space | 与「会话工作区」混叫「工作区」 | 已定（`F-0201`） |
| **会话运行目录** | **会话工作区** | session workspace | 混给 `task_space` | 已定（`F-0201`） |
| **研究分支标签 (`branch:`)** | **研究线** | research line | ~~工作线~~（Android 残留）、~~赛道~~、~~分轨~~、~~业务线~~ | 已定 |
| **精选子图集合** | **专题** | topic | ~~主题~~（`主题` 仅用于浅色/深色 `theme`） | 已定 |
| **AI 执行方** | **智能体**（子任务称 **子智能体**；具体工具直呼 Claude Code / Codex / Gemini） | agent (`subagent`) | 裸 `Agent`、~~子代理~~、~~协同体~~ | 已定 |
| **一次对话执行** | **会话** | session | ~~运行实例~~（用户界面） | 已定 |
| **AI 接入提供方** | **提供方**（对外宣传可称 **Harness**，如「9 大 Harness」） | provider / harness | ~~提供商~~ | 已定 |
| **接入的个人电脑** | **远程电脑**（首次技术说明注 `Remote Worker / Tunnel`） | remote computer (`Worker / Tunnel`) | ~~工作节点~~（Android 残留）、~~隧道端~~、~~算力面~~ | 已定 |
| **设备接入入口 / 菜单动作** | **无缝设备接入**（区分于已接入设备实体「远程电脑」） | Seamless device link | ~~接入本地电脑~~、~~Connect local computer~~ | 已定（`D-0977`） |
| **需要人拍板的队列** | **待你处理**（`needs.title`） | Needs you | 混用「待处理」与「待你处理」 | 已定 |
| **两阶段审阅** | 统称 **审阅**（`review`）：计划阶段叫 **审批**（`approval`），结果阶段叫 **验收**（`acceptance`），拍板选方案叫 **决策**（`decision`） | review (`approval` / `acceptance` / `decision`) | ~~评审~~、~~裁决~~、~~治理面~~、~~审阅流~~ | 已定 |
| **多轮自动实验** | **自动研究**（宣传/技术文档可注 `Auto-Research` / `RRSI`） | Auto-Research (`RRSI`) | ~~Auto-Research/RSI 闭环~~、~~托管闭环~~ | 已定 |
| **安全边界** | **安全规则**（不可绕过，Go 内共 7 条；`i18n-zh.js` 需补齐第 7 条 `roadmap_proposal_human_only`） | safety rules | ~~硬红线~~、~~硬安全红线护栏~~、~~护栏体系~~ | 已定 |
| **产出子栏目** | **发布**（`Distribution`）、**推广**（`Outreach`） | Distribution / Outreach | ~~分发~~ | 已定（`T-0032`） |
| **属性侧栏** | **节点详情** | Node details | ~~Attributes~~ / 混叫属性面 | 已定（`T-0032`） |
| **手机 / 桌面端** | **手机** / **手机版**（`设置 › 手机`）；**电脑** / **桌面版** | Mobile / Desktop | ~~移动端~~（与「手机」混用）、~~双端一致~~ | 已定 |
| **凭据 / 覆盖 / 检查** | **凭据**、**覆盖**、**检查命令**（或统一 **门禁命令**） | credentials / override / check command | ~~凭证~~、~~覆写~~、~~关卡~~ | 已定 |
| **评论** | **评论** | Comments | 禁用混用「批注」「留言」（`comments.*` 全统一为评论；原官网 `hero.lead` 保留历史标语） | **已定（`D-0958`）** |

---

## 三、地图与 5 种视图命名（重点修正「力导向」） {#views}

| 视图 | 统一中文 | 统一 English | 备注 / 现状 | 状态 |
| --- | --- | --- | --- | --- |
| **总入口** | **地图** | Map | 顶栏主入口 | 已定 |
| **主线演进视图** | **路线图** | Roadmap | 带分支、停滞标记与调整建议（Diff） | 已定 |
| **节点连线视图（原 `力导向`）** | **关系图谱**（短标签：`关系图`） | Graph | 对齐 Obsidian；原 `graph.force` 与 `graph.physics` 撞名都叫「力导向」，`graph.physics` 同步改为 **布局与间距**（EN: `Spacing & physics`），内部滑块对齐 Obsidian：`向心力 / 排斥力 / 吸引力 / 连线长度` | **已定（`D-0956`）** |
| **层级导图视图** | **思维导图** | Mind map | 取代混用的「思维图」 | **已定（`D-0957`）** |
| **日期 + 研究线泳道视图** | **时间节点图**（列表/排期视图叫 **时间线**） | Timeline graph / Timeline | 修正 Android 英文误译 `Time-node` | 已定 |
| **单节点邻域** | **局部关系图**（专题内称 **节点图 / 子图**） | Local graph / Subgraph | 对齐 Obsidian，区分于全项目关系图谱 | 已定（`D-0956`） |

---

## 四、21 种节点类型（严格对齐 `i18n-zh.js` 全量枚举） {#node-types}

| Key | 统一中文 | English | 备注 / 需清理的漂移 |
| --- | --- | --- | --- |
| `type.idea` | **想法** | Idea | — |
| `type.question` | **问题** | Question | — |
| `type.claim` | **论断** | Claim | 清理混用的「论点」（**已定 `D-0959`**） |
| `type.evidence` | **证据** | Evidence | — |
| `type.story` | **故事线**（建议取代「叙事」） | Story | 对齐 `nav.story`，去掉书面腔「叙事」 |
| `type.related_work` | **相关工作** | Related work | — |
| `type.method` | **方法** | Method | — |
| `type.experiment` | **实验** | Experiment | — |
| `type.topic` | **专题** | Topic | 勿与 `theme`（主题）混淆 |
| `type.run` | **运行** | Run | — |
| `type.task` | **任务** | Task | — |
| `type.milestone` | **里程碑** | Milestone | — |
| `type.artifact` | **产物** | Artifact | 导航栏目叫「产出」，节点类型叫「产物」；勿再混用「交付物 / 成果」 |
| `type.resource` | **资源** | Resource | — |
| `type.agent` | **智能体** | Agent | — |
| `type.host` | **主机** | Host | — |
| `type.production` | **制作** | Production | — |
| `type.outreach` | **推广** | Outreach | — |
| `type.decision` | **决策** | Decision | — |
| `type.source` | **来源** | Source | — |
| `type.note` | **笔记** | Note | — |

---

## 五、不自然用词、误译与 AI 黑话替换表（ZH / EN） {#replace}

| 问题用词（禁用 / 替换） | 统一改为（说人话） | 涉及位置 / 数量 |
| --- | --- | --- |
| `力导向` / `力导图` | **关系图谱**（短标签 `关系图`）；物理页改 **布局与间距** | Web 5×、Android 3×、Go `ui_targets.go` |
| `降级（Tab）`（明显误译） | **缩进（Tab）** | `i18n-zh.js:1423 topic.indent` |
| `图谱控制面` / `控制面` / `control plane` | **研究工作台** / `research workbench` | 官网 & `F-0367`（已清零） |
| `闭环` / `closed loop` | **完整流程 / 走完一轮协作 / 自动研究** | `i18n-zh.js:155, 6692` 等 |
| `沉淀` | **保存 / 记录 / 串起** | `i18n-zh.js:7212` 等 |
| `硬红线` / `硬安全红线护栏` / `预期安全护栏` | **安全规则（不可绕过） / 这是正常保护** | `i18n-zh.js` 15×（且补齐第 7 条！） |
| `置信度` / `冷静期缓冲` / `连续上限熔断` / `降权` | **把握度 / 执行前等待 / 连续多次后暂停转交 / 降低权重** | 自动审批 UI `i18n-zh.js:7168-7688` |
| `映射函数` / `幂指数 γ` / `入度 + 出度` / `枢纽强对比` / `弧度` | **缩放曲线 / 变化强度 / 连入 + 连出 / 突出重点节点 / 标记间距角度** | `i18n-zh.js:5189-5219` + Android |
| `派发契约` / `运行契约` / `计划交付物` | **任务说明 / 运行要求 / 计划文档** | `i18n-zh.js:716, 959-1046, 3099, 3136` + `server_zh` + Android |
| `幂等投递键` / `加密落库` / `零触达入口` | **去重编号（可选） / 加密保存 / 很少使用的入口** | `i18n-zh.js:7087, 7742, 6736` |
| `工程`（EN=`project`）/ `工程空间` | **项目** | Web 71×、Android 45× |
| `工作线` / `工作节点` / `Time-node` | **研究线 / 远程电脑 / Timeline** | Android `values-zh` / `values` |
| `端到端旅程` / `核心跃迁` / `沉稳工作台` / `实测口径` / `原语` | **怎么用 / 主要更新 / 同一个工作台 / 当前默认限制 / 基本操作** | 官网 & 文档（已清零） |
| `拉起` / `签出锁` / `预热探测` / `聚光灯` / `单调平滑` / `作用域` | **启动 / 占用（任务锁） / 开始检测 / 高亮引导 / 平滑（不回弹） / 生效范围** | P2 润色项 |
| `连接/启用` 场景下的 `挂载`；`改用/默认` 场景下的 `回退/降级` | **连接 / 启用**；**改用 / 自动切换 / 恢复默认** | 仅操作系统目录挂载保留 `挂载` |
| `接入本地电脑` / `Connect local computer` | **无缝设备接入** / **Seamless device link**（已接入的设备实体仍称 **远程电脑** / **remote computer**） | `i18n-zh.js` / `i18n-en.js`、`session-sidebar.js`、`session-workspace.js`（`D-0977`） |
| 重复 key Bug | 去重 `action.delete`（`L505-506`）与 **`inspector.media_hint`（`L905` vs `L909` 内容不同）** | `i18n-zh.js` |

---

## 六、写作原则与技术词边界（合并 `D-0637` / `D-0691` / `T-0814` / `T-0834`） {#tone}

1. **说人话，先讲能做什么**：短句直白，不用「基于图谱控制面沉淀闭环」「赋能底座抓手」等黑话。
2. **一概念一词**：产品 UI、官网、帮助文档统一套用本词表。
3. **常见专有名词与数字正常用，少造内部缩写**（`D-0691` / `T-0814`）：
   - 正常保留：`Claude Code`、`Codex`、`Gemini`、`DeepSeek Harness`、`Harness`、`MCP`、`Git Worktree`、`RRSI`、`Auto-Research`、`Tunnel`、`SSH`、`GPU`、`SQLite`、`API`、`Webhook`、`AGPL-3.0`、`Roadmap`、`DAgger`、`BC`、`PPO` 等行业共识词。
   - **避免自造或生僻缩写**；确需使用时在首次出现处括号写全称或白话解释。
4. **仅在开发 / API / 高级设置页保留的技术词**（不要过度翻译）：`unit`（API 字段）、`worktree`（加首次 tooltip）、`loopback` / `回环`、`revoke` / `吊销`、`redacted` / `脱敏`、`sandbox` / `沙箱`、`telemetry` / `遥测`、`token` / `令牌`、`throughput` / `吞吐`、`OAuth 2.1 + PKCE`、`AES-GCM`、`SSRF`、`PTY`、`stdio`、`JSONL`、`TLS`。
5. **不把细枝末节塞进营销对比表或首屏**：例如首屏/对比表写 `9 大 Harness · 30 MCP · Worktree`，不写 `21×17`、`12 ACP`、`单 Go 二进制`、`7 条安全底线`。

---

## 七、落地与门禁路线（本统一文档获批后执行） {#rollout}

1. **全部 4 项决策已拍板定稿**：`D-0956`（`关系图谱` / `局部关系图` / `布局与间距`）、`D-0957`（`思维导图`）、`D-0958`（`评论`）、`D-0959`（`论断` / `故事线`）。
2. **落仓唯一词表**：提交本文件至 `ARK-Studio/docs/GLOSSARY.md`（与 `F-0398` 保持镜像同步），并在 `scripts/dev/i18n_audit.py` 新增 `--glossary` 轻量检查（先 warn 再棘轮，防回流）。
3. **Wave 1（产品端，另开审批任务）**：批量修正 `i18n-zh.js` / `i18n-en.js`（含补齐第 7 条安全规则 + 去重 2 处重复 key）、`i18n_server_zh.js`、Android `values-zh/*.xml`、Go `ui_targets.go`/`docs_tools.go`。
4. **Wave 2（文档与官网）**：同步 `F-0367`、官网 `ark-studio-site`、以及 `ARK-Studio-Public/docs/guide/` 3 篇漂移指南。
