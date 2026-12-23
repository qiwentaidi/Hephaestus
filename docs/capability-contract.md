# 能力契约：让"用没用工具"成为可判定的事

> 目标：用一个机制同时解决「web_search 调用率低」「工具调用积极性低」「多场景复用」，而不是每个问题单独打补丁。
> 依据：本仓库 `backend/lib/pentest/taskengine/**`、`db/schema.sql`、norma v0.5.1。

## 1. 三个问题其实是一个

现状：引擎只约束**结论能不能提交**（`prove_goal` 两道闸），不约束**结论拿什么支撑**。
工具用不用、证据够不够，全在模型的自由裁量里，而这件事恰恰是**可判定**的：
`activity` 表已经有 `tool / tool_use_id / is_error / node_id`（`db/schema.sql:299-316`），
`record_fact` 已经有 `confidence: observed|inferred`（`agent/tools.go:1559-1561`）。

也就是说：**能判的东西没判，靠提示词去劝。**

模型不用工具的四个真实原因，对应四层机制：

| 原因 | 表现 | 现状 | 机制 |
|---|---|---|---|
| 看不见 | 工具不在该角色工具集 | 角色白名单静态删除 | L1 准入 |
| 不会用 | 描述只讲"是什么"，不讲"何时用" | `web_search` 描述是负面口径 | L2 契约 |
| 用了没收益 | 返回不可消费（`deepseek` 后端只有 URL） | 无输出形状约定 | L2 契约 |
| 用了没人管 | 不调也能交差 | 无义务、无度量 | L3 义务 / L4 度量 |

## 2. L1 准入：按步组装，而不是按角色删除

现在 `resolveExecutionTools` 只能删（`execution_policy.go:27-46`）；DSH 的做法是每步按 readiness 组装，
"声明 / 描述 / 分发"同源（`dsh-tool-web` 的 `searchReady`）。

移植过来就是一个函数：

```
Admit(step) = Role allows
            ∧ capability ready   // 凭据/拓扑/范围可用
            ∧ phase allows       // 终局收尾不探测
```

价值：**消除"给了工具但一调就错"的负反馈**。工具不可用时它根本不出现，模型不会学到"这个工具没用"。

## 3. L2 契约：每个工具声明四件事

```
Capability {
  when      // 触发线索：自然语言 + 可选结构化谓词
  cost      // 延迟 / 费用 / 副作用等级
  yields    // 输出形状：哪些字段可被下游消费
  evidence_for // 它能支撑哪类结论（关键）
}
```

两个直接落点：

1. `web_search` 描述从 "metadata only … makes an external network request" 改为
   "获取当前信息"，输出强制 `sources[].summary` + 末尾引用指令（照抄 DSH 的结果形态即可，
   `dsh-tool-web/src/search.ts:85-107`）。**负面口径改成成本口径**（"一次搜索消耗一次外部请求"），
   而不是警告。
2. `evidence_for: external_fact`。这就是搜索和"外部事实"这类结论之间的绑定点，也是 L3 的输入。

同时把"收益"做出来：低质量后端（`deepseek` legacy 的 URL-only 结果）不该出现在默认路径上——
义务门再硬，如果每次搜都拿不到东西，模型会学会把所有结论降级成 `inferred`（见 §6 风险）。

## 4. L3 义务：把 `prove_goal` 的原则下沉到 artifact 层

这是核心。现在 `prove_goal` 要求"结论必须有证据"（`db/completion.go:77-124`），
但证据本身可以是**凭空写的文本**：`record_fact` 只校验 summary 非空（`agent/tools.go:1549-1551`），
`confidence` 是自由文本，不校验枚举、不关联任何调用记录。

### 规则

| basis | 引擎校验 | 豁免 |
|---|---|---|
| `observed` | 必须关联到本任务一次成功工具调用（按 `node_id` 或时间窗查 `activity`） | — |
| `external` | 必须关联到一次成功的 `web_search` 调用 | — |
| `inferred` | 免证据 | 在态势里标黄，计入 inferred 比例 |

### 已核实的关联路径（无需迁移）

`worker.go:489-494` 的 `emitWrap` 在每条 activity 上写入 `NodeID = 意图 id`，`Worker = worker 名`：

```go
emitWrap := func(r db.Activity) {
    if emit != nil {
        r.NodeID, r.Worker = &intentID, name
        emit(r)
    }
}
```

于是义务门就是一条查询，不需要新表、不需要改 schema：

```sql
SELECT count(*) FROM activity
WHERE exploration_id=$1 AND node_id=$2      -- 意图 id
  AND tool='web_search' AND is_error=false
```

落点：`recordOneFact`（`agent/tools.go:1548-1582`）在写节点前拿到当前意图 id 就能判定；
mainagent 的直投事实没有意图上下文（`node_id` 为空），退化为"允许但强制标 `inferred`"。
另注意：`observed` 不能只认 `traffic_*`（该工具在当前装配点可能未注入），应按"任意非 web 的成功工具调用"判定。

### 关键设计：**必须有降级路径**

模型可以选择把结论标成 `inferred` 来绕过证据要求——这是**故意的**。
理由：强制搜索会在明显不需要搜的问题上浪费调用；而"我判断这是 CVE-2021-44228"这种话，
标成 inferred 是诚实的。代价由交付质量承担：`prove_goal` 要求关键目标的支撑证据是
`observed`/`external`，inferred 比例会进态势和看板。

于是"搜索"从**被命令的动作**变成**结论的货币**：想下这个结论，就得先付证据。

### 与"工具积极性"的同一性

这条规则不针对搜索。任何场景下，"我确认了 X"都必须能指到"我是怎么知道的"。
搜索只是 `external_fact` 这一类结论的证据来源。**同一套规则同时治两种积极性。**

## 5. L4 度量：`activity` 表已经是现成的埋点

`activity(tool, tool_use_id, is_error, node_id, worker)` 可以直接算出：

- 每工具：调用数 / 成功率 / **产出率**（调用后 N 秒内产生 fact 或 finding 的比例）
- 每角色：工具面覆盖（用了几类能力）
- 每任务：inferred 比例、无证据结论数

三个用途：① 低产出工具自动降级（或提示"近期不可靠"）；② 场景包调参（换 provider / 改描述）；
③ 交付时给用户看证据链。这层不需要新表。

## 6. 风险：只加义务不加收益，会被绕过

- 模型会学会把所有结论标 `inferred` → 义务门形同虚设。
- 对策必须成对：L2 的结果质量 + L4 的 inferred 比例可见 + `prove_goal` 对证据等级的硬要求。
- 另外要防"为过闸而搜索"：一次搜索就为了拿一个 tool_use_id，结果没人读——
  用产出率看板抓这种空转，而不是加更多提示词。

## 7. 多场景：把内核和场景包分开

现在 `taskengine` 里混了三层：

| 层 | 内容 | 例子 |
|---|---|---|
| 通用内核 | frontier、claim CAS、状态机、两道闸、触发唤醒、失败迁移 | `engine.go`、`db/exploration.go` |
| 领域语义 | 节点类型、边、验收谓词 | intent/fact/finding、scope/asset、`GoalReview` 六段文本 |
| 角色提示词 | 决策策略 | `plannerDefaultTmpl` 等 |

抽成一个接口，内核不认识"渗透"：

```
Scenario {
  NodeKinds   // 渗透: intent/fact/finding；审计: finding/rule；应急: alert/timeline
  Edges       // derived_from / yields / proves ...
  Capabilities// 该领域的能力清单（含 evidence_for）
  Obligations // 哪类结论必须有哪类证据
  Acceptance  // 领域验收谓词，替代写死的 prove_goal 六段文本
  Roles       // 角色 + 工具白名单 + 提示词
}
```

**迁移顺序（低风险，不要先做框架）**：

1. 把 `KindIntent/KindFact/KindFinding` 收敛到常量表 + `Scenario` 结构体（不改行为，只改引用）。
2. 把 `prove_goal` 的六段校验抽成 `Acceptance` 的默认实现（渗透 pack 用它）。
3. 新增第二个场景包（合规核查或代码审计），只用现有 kernel，验证抽象够不够。
4. 最后才谈拆包/多租户。

## 8. 但别把所有任务都塞进状态机

"多场景"的另一半是**任务形态**，不是领域。三档，按复杂度选：

| 档位 | 适用 | 状态载体 | 现有能力 |
|---|---|---|---|
| L0 对话 | 一次性问答、查资料 | 对话 | mainagent 直接支持 |
| L1 harness | 单目标短任务（≤10 步） | 对话 + 少量文件 | norma `agentcore` + 本套能力契约 |
| L2 图编排 | 长任务、多方向、要交付审计 | Postgres 图 | ARTEX |

判据：目标是否可量化、是否跨会话、是否需要审计追溯。
大多数新场景其实是 L0/L1——硬上 L2 就会重演"适配成本高"的老问题。

## 9. 落地清单

**P0（不动 schema，一周量级）**

- `web_search`：改描述口径；输出强制 summary；默认后端从 `deepseek` legacy 切到 `deepseek-search`，
  并放开设置白名单（`websearch_settings.go:55`、`AIWebSearchCard.tsx:29`）。
- `record_fact`：`confidence` 收成枚举（observed/external/inferred，缺省 inferred）；
  `observed`/`external` 校验能关联到 `activity` 里的成功调用。
- `planner` 态势加两项：inferred 比例、近 N 条无证据结论。

**P1**

- 工具产出率查询 + 设置页看板（纯 SQL，无迁移）。
- `Scenario` 常量表与 `Acceptance` 接口（行为不变）。
- 按步准入（L1）接到 `resolveExecutionTools`。

**P2**

- 第二个场景包验证内核抽象。
- L1 harness 档位（短任务跳过图，直接跑一个带契约的 agent）。
- 动态深挖：给 planner 一个起临时 subagent 的工具，产出必须回图成 fact（用 norma 现成的 `subagent` 包）。

## 10. norma 作为通用内核：边界与扩展点

### 现状：已经基本干净

- norma 的 `tool` 包全是通用能力（文件、Bash、shell session、ripgrep、web、sleep、task、todo、ask、memory），
  `DefaultTools()` 只有 `Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash/Sleep`（`tool/registry.go:62-67`）。
- 渗透语义的工具（`record_fact`、`report_finding`、`traffic_*`、`add_intent`、`prove_goal`）
  全部在 Hephaestus 侧注入（`agent/tools.go`、`tools_insert.go`）。
- 结论：**"工具只承担渗透场景"不是 norma 的问题，而是现在只有一份场景包。**

### 三个要补的扩展点（增量，不动现有工具）

1. **Capability 元数据**。`Spec`（`tool/tool.go:103-126`）目前只有
   `Name/Description/Prompt/Schema/ReadOnly/Concurrent/Permissions/Run`，缺：
   `Risk`（read/write/exec/network）、`Evidence`（能支撑哪类结论）、`Cost`、`When`（触发线索）。
   场景包据此声明能力，宿主据此做准入、义务校验和产出率统计。
2. **Prompt 通道**。`Registry.Schemas()` 把 `Prompt` 直接拼进 description（`tool/registry.go:44-58`），
   没有条件渲染、没有顺序、没有"工具不可见时一并消失"。要么给 `Prompt` 加 `When` 条件，
   要么升级成可注册的 prompt section（DSH 的做法）。
3. **Policy 抽象**。`Permissions` 回调把语义写死在工具内部
   （`permission.AskUser("web search: " + query)`）。通用做法是工具只声明 `Risk`，
   由宿主提供策略（范围外拒绝 / 网络需审批 / 写操作留痕）。

### 不要搬进去的

- 图与状态机（frontier、`ClaimIntent`、`prove_goal`、两道闸）。那是**编排**，不是运行时；
  搬进 norma 会让它重新变回一个渗透框架。
- 领域节点类型（intent/fact/finding）与验收谓词。

### 样板：web_search 作为「默认能力包」

DSH 把 web_search 做成默认开启的**插件包**，而不是内核硬编码，也不是宿主临时代码：

| DSH 包 | 职责 |
|---|---|
| `dsh-tool-web` | 工具契约：schema、描述、参数上限、结果格式化、presentation |
| `dsh-web-search-deepseek` | 检索 provider：端点、鉴权、结果解析（另有直连 Search/Fetch API 的实现） |
| `dsh-client-ui-settings-web-search` | 设置页：启用、后端选择、Base URL |

默认开启但模块化：契约归能力包，provider 可替换，开关在设置。这一模式可以直接对应到 norma：

| norma 现状 | 缺什么 |
|---|---|
| `tool.NewWebSearch(cfg)`（`tool/websearch.go:84`） | 输出是裸 JSON `{backend,query,results}`，无 summary、无引用指令 |
| `agentcore.Options.EnableWebSearch`（`agentcore.go:300-310`） | 默认开启策略在宿主，不在能力包；工具描述是负面口径 |
| `WebSearchProbe`（已导出，`websearch.go:182`） | `searchProvider` 是包内私有接口，第三方无法注册新后端 |

**决策：web_search 属于 norma 的默认能力集，不属于场景包，也不做宿主自建工具。**
理由是它跨场景复用（代码审计同样要查 CVE/用法），自建会和 `EnableWebSearch` 重复、把契约拆散在两处。

代价要认：`DecorateTool` 只能换描述与 schema（`agent/toolcatalog.go:21-29`，`Run` 仍委托原工具），
所以**输出格式化必须改 norma**——这是选择"能力包"路线的唯一额外成本。

宿主侧顺带修一个现存缺陷：`agent.ToolResolve` 被置为 `nil`（`coordinator.go:96`），
导致"按 agent 覆写工具描述/schema"的通道完全失效（`assembly.go:66-68`）。
web_search 的描述口径本该走这条通道定制，现在走不通。

### 判定标准

- `grep -ri "pentest\|vuln\|exploit" norma/` 应为空 ⇒ 内核干净。
- 新增一个场景不需要改 norma，只新增一个 provider 包 ⇒ 扩展点够用。

### 迁移顺序

1. norma 增量加 Capability 字段（给默认值，现有工具零改动）。
2. norma 加 `Policy` 接口（`Risk → Decision`），保留 `Permissions` 作为兼容路径。
3. Hephaestus 抽 `Scenario` 接口，把渗透变成第一个 pack（行为不变）。
4. 用第二个 pack（代码审计）验证扩展点；验证不过再回头改，而不是提前设计通用框架。

## 11. 实现状态

| 项 | 位置 | 状态 |
|---|---|---|
| 证据契约：`confidence` 三值 + 工具调用校验 | `agent/tools.go` `recordOneFact`/`checkFactEvidence`，`db/evidence.go` 新增 `SuccessfulToolCalls` | 已实现 |
| 元工具不算证据（防"写两遍自证"） | `agent/tools.go` `factConfidenceMetaTools` | 已实现 |
| 态势证据配比 `facts_evidence` | `agent/tools.go` `graphOverviewData` | 已实现 |
| `prove_goal` 拒绝 inferred 证据 | `agent/tools.go` `proveGoal` | 已实现 |
| web_search 契约对齐（queries 数组、MaxResults/MaxQueries/SummaryMaxChars、Count、SearchTimeoutMs） | norma v0.7.0（`go.mod` replace） | 已发布 |
| WebFetch 上限可配（TimeoutMs / MaxOutputChars） | norma v0.7.0 | 已发布 |
| `PinnedContext`（请求级 verbatim 常驻，compaction 抹不掉）+ `MaxTotalTokens`（硬 token 预算，`ReasonTokenBudgetExhausted`） | norma v0.9.0（`go.mod` replace）；`PinnedContext` 已接入 planner/worker（见下）；`MaxTotalTokens` 尚未接配置 | 已发布 |
| fact 观察卡：observed/external 必填 conditions / observed / not_proven / evidence_quote；quote 必须命中本意图某条成功 `tool_result`（可带 evidence_tool_use_id），payload 记 evidence_activity_id/tool_use_id/tool | `agent/tools.go` `checkFactEvidence`、`db/evidence.go` `EvidenceToolResults` | 已实现 |
| 观察卡进 `graph_overview`（conditions/observed/not_proven）与 compaction 输入 | `agent/tools.go` `graphOverviewData`、`agent/compaction.go` | 已实现 |
| 关键观察卡经 Norma `PinnedContext` 逐请求重发（planner / worker） | `agent/pinned_context.go`、`agent/planner.go`、`agent/worker.go` | 已实现 |
| `goal.objective = reach | coverage`；goal 拆解/ set_goals 分类并持久化 | `agent/tools.go` `goalItem`、`agent/goals.go`、`db/coverage.go` | 已实现 |
| 覆盖单元账本 `exploration_coverage_units`（unresolved/in_progress/tested_clean/finding/not_applicable/waived）；`add_coverage_units` / `list_coverage_units` / `resolve_coverage_unit`；`add_intent.coverage_unit_ids` 认领 | `db/coverage.go`、`agent/coverage.go` | 已实现 |
| 覆盖闸：coverage goal 无单元/有未关闭单元 → 拒绝 `prove_goal`；任务终局 `checkReviewedGoals` 再查 | `db/completion.go`、`db/coverage.go` `checkCoverageGoal`/`checkCoverageGate` | 已实现 |
| `graph_overview.coverage_units` 盲区计数与列表、`goals[].objective` | `agent/tools.go` `graphOverviewData` | 已实现 |
| 后端可选性 + auto 显示修正 | `taskengine/websearch_settings.go` | 已实现 |
| 设置页后端枚举 | `frontend/.../AIWebSearchCard.tsx`、`lib/api/ai-web-search.ts` | 已实现 |
| 效果测试（SQLite + PostgreSQL 双引擎） | `taskengine/evidence_contract_test.go`、`runtime_integration_test.go` | 通过 |
| 按步准入 / 工具产出率 / Scenario 接口 | — | 未开始 |

`ToolResolve` 接线未做，且不该当成小修：本仓库没有它依赖的 agent-tools 表，
注释指向的 `server/assembly.go` 也不存在。场景化描述覆写应走
`DecorateTool` 的后装配通道（`findingWorkflowTools` 就是范例），不要复活这个死钩子。

## 12. 参考实现：CodeScan-Artex（AGPL-3.0，只借鉴设计）

同源的 ARTEX fork（`github.com/Autumn-27/artex` + norma SDK），用同一套引擎、双图与
意图生命周期做静态代码审计。四个可借鉴的点：

1. **工具面是"一个可替换的策略文件"**：`agent/codeaudit_tools.go` 定义该场景的通用
   工具集（只有 Read/Write/Edit/MultiEdit/LS/Glob/Grep）与兜底黑名单，并在
   `AugmentTools` 的最后一步执行剔除。能力面集中一处，而不是散在各角色提示词里。
2. **三层防线，中间层才是载荷**：基础集只构造安全工具 → 装配层不注入 MCP、流量工具
   与自定义工具 → 末端按名字剔除。作者自己写明"黑名单无法穷举用户自定义工具名"。
3. **资产图扩展而非替换**：保留既有域名/IP/服务类型，新增 `app`/`endpoint`
   （url/method/params/permission/file:line），用锚点连回探索图。
4. **提示词迁移是真实运维问题**：`agent_prompts` 是 first-insert-only，换场景必须显式
   覆盖一次并打 setting 标记（`prompts.codeaudit_v1`），否则老库会继续按旧场景行动。

注意许可证：**AGPL-3.0**。可以借鉴设计与模式，但不要把它的代码并入本仓库，除非接受
传染性条款。

### 与它的两处取舍差异（本项目决策）

1. **不做单脑 Agent**。它额外提供「独立审计」——一个人走完代码结构 → 接口 → 权限 →
   数据流 → 定论。本项目不走这条路：所有场景都只经由 planner / worker 的编排链路，
   于是场景差异全部压在**worker 的工具面**与**验收谓词**上，而不是再养一套单会话流程。
2. **不照搬"删掉 Bash"**。它为了守住"纯静态、不出网"把 Bash/WebFetch 从装配层物理删除，
   代价是**失去二次校验**：结论只能靠换角度重读源码来复核。本项目保留执行能力，改用
   约束替代删除——
   - 分阶段：静态阶段只给只读源码工具，验证阶段才挂 Bash / HTTP；
   - 源码只读：被测源码不被 Write 改动（写只落任务工作目录）；
   - 出网受控：只能打 `add_task_scope` 内的资产（现有资产拦截规则）；
   - 全程留痕：走记录代理，动态证据可回溯成 `observed`。

它没有 scope/资产模型，所以只能靠删工具保安全；本项目有，才能"保留能力 + 约束住范围"。

## 13. 明确不做

- **不靠加提示词**：搜索提示词缺失已经证明了这条路的上限。
- **不强制每步搜索**：浪费调用，且破坏模型对"该不该搜"的判断。
- **不立刻重写成通用编排框架**：先抽接口、跑通第二个场景，再决定要不要拆包。
- **不用"审批"当积极性手段**：`ModeBypass` 已经说明这条不成立，反而制造摩擦。

## 14. 待办（架构）

按优先级记录，尚未排期：

1. **工作台独立对话并入 taskengine**。当前「AI 渗透工作台 → 对话」走 `lib/pentest` 的
   `AgentLoop` + `SystemToolCatalog`（`handlers/ai/ai_pentest.go:360`），与任务/编排链路
   是两套工具装配；该链路没有 `web_search`，也不受场景开关控制。目标：把它做成
   taskengine 内的一个独立 Agent，废弃这套独立逻辑，让对话、任务、场景共用同一份能力面
   与证据契约。
2. **代码审计的 goals 拆解提示词**：现仍为渗透口径（会把目标拆成攻击面/资产）。
3. **`report_finding` 的 `file` / `line` 字段**：代码审计目前靠 `target = 路径:行号` 兜底。
4. **编排列表响应补 `scenario`**：前端列表徽标读取 `run.scenario`，后端列表投影尚未返回。

## 15. 场景设计规范（后续所有场景统一遵循）

新建任务的交互骨架只有一套，场景只改变"主体输入"的含义，不新增第二套表单：

1. **场景选择置顶**：分段选择（渗透测试 / 代码审计 / …），默认第一个；切换场景时只切换主体输入与校验，不重排其它字段。
2. **一个主体输入**：每个场景只暴露一个"主体输入"框，把该场景的核心输入与目标合并在一起——渗透是"目标 + 目标资产"，代码审计是"仓库地址/源码路径 + 审计要求"。其余（模型、并发、关联任务）都是次要项，放在主体输入之后。
3. **解析在后端兜底**：主体输入里的结构化部分（如仓库地址、路径）可以前端抽取成独立字段提交，但后端必须能独立识别/校验，不能依赖前端拼装。
4. **场景差异只落在三处**：主体输入的解析、`scenario` 分支（工具面/提示词）、验收谓词；引擎与证据契约不变。
5. **新增场景的清单**：加一个 segment + 主体输入解析 + `scenario` 常量 + 工具面策略 + 提示词 + 验收谓词。不新增独立对话流程，不做单脑 Agent（见 §12 决策）。
