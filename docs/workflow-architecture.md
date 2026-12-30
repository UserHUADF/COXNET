# 工作流架构与恢复规则

工作台把计算、写作和验收拆成可单独执行的步骤。浏览器展示可运行范围，服务端在提交时再次判断状态、版本、依赖和额度。一个项目可以保留多轮历史，只有当前可操作的那一轮能推进。

## 从示例到第一份成果

1. 创建「复杂网络论文」项目，保留「打开网络实验，不自动运行」。
2. 点击「载入示例边表」。工作台保存[合成 CSV](./assets/network-example.csv)，自动选中有向网络、权重列 3、时间列 4、6 个时间窗、删边预算 14。预览应为 42 次事件、15 个节点、35 条有向唯一边、总权重 396。
3. 点击「运行本机实验」查看图表和报告。点击「下载实验 ZIP」保留本次计算。此时没有启动论文工作流，也没有占用模型额度。
4. 需要撰写论文时，先在「资料与文献」核验准备引用的来源。回到「自动工作流」核对数据版本、写作语言和本次终点，再点击「启动工作流」。若未配置模型，默认只跑第 1 步「网络数据体检」。数据未选时会保留待补项，理论稿也可继续。
5. 在下一步选择「用稿件验收」。可以选工作区已有 Markdown，也可以「写入新稿件」后「保存并预览」。核对正文、路径、版本和摘要后才点击「确认验收」。本模板的 12 个写作步骤都接受作者稿件。第 1、5、15 步在本机计算或核对，点击「继续未完成的步骤」执行选定范围。

可随时配置研究模型，再刷新工作流并选择新的执行范围。若本轮已绑定模型连接，换用其他连接前应保留已有成果并新开一轮。没有硬性要求作者启用自动写作。

### 稿件与文献

- 保存和验收是两个操作。新稿件保存在 `drafts/workflow/`，文件名含步骤键和内容摘要前缀。相同内容可复用。写入后核对完整 SHA-256、路径、原文和字节数，预览时再读取指定版本。
- 稿件最多 32 KiB，按 UTF-8 字节数计算。未保存的草稿按项目暂存在当前浏览器标签页的内存中。切换项目可以恢复，刷新页面或关闭标签页会丢失，离开前请保存。若别处已改变本轮的待验收步骤，只能另存或放弃旧草稿。
- 启动时固定本轮可引用来源。文献库中后来添加的来源不会自动进入旧轮次。使用 `[@key1; @key2]`、`[cite:key1,key2]` 或 `\cite{key1,key2}` 时，所有键都必须存在于本轮来源中。正文中的代码块和行内代码示例不计入引用。引用键通过校验后，作者仍需核实论断和原文是否一致。

## 模块如何协作

```mermaid
flowchart TD
    UI["工作流面板与对话建议"] --> Plan["读取项目快照和本轮版本"]
    Plan --> Command["提交命令与请求编号"]
    Command --> Replay{"已有相同请求"}
    Replay -->|相同参数| Receipt["返回现有结果"]
    Replay -->|同号不同参数| Conflict["返回冲突"]
    Replay -->|新请求| Transition["校验状态、步骤顺序、范围和预算"]
    Transition --> Store["事务内更新运行、任务、回执与事件"]
    Store -->|需要执行| Worker["准备本步的固定输入"]
    Worker --> Local["本机计算与检查"]
    Worker --> Model["按需调用已选模型或执行器"]
    Local --> Result["保存成果并推进或等待确认"]
    Model --> Result
    Store -->|验收已有稿件| Result
    Result --> Plan
```

| 范围 | 代码入口 | 主要职责 |
| --- | --- | --- |
| 模板与顺序 | [workflow_definitions.go](../internal/workbench/workflow_definitions.go) · [workflow_step_order.go](../internal/workbench/workflow_step_order.go) | 用同一组定义描述步骤、硬依赖、可选性、检查点、本机执行和手工验收能力。新运行检查完整顺序，历史成果按原序号解释。 |
| 启动准备 | [workflow_snapshot.go](../internal/workbench/workflow_snapshot.go) · [workflow_config.go](../internal/workbench/workflow_config.go) | 在一致的读取事务中取得当前运行、额度与已核验文献数。执行时按本轮保存的材料、证据和参数读取。 |
| 命令与状态 | [workflow_commands.go](../internal/workbench/workflow_commands.go) · [workflow_transition.go](../internal/workbench/workflow_transition.go) · [workflow_replay.go](../internal/workbench/workflow_replay.go) | 先匹配重复请求，再规划状态变化，最后在同一事务内更新运行和队列。手工验收另有[版本核对](../internal/workbench/workflow_acceptance.go)。 |
| 任务执行 | [workflow_execution.go](../internal/workbench/workflow_execution.go) · [workflow_progress.go](../internal/workbench/workflow_progress.go) | 校验当前序号、固定标题与输入，按条件选择模型。任务结束时决定前进、暂停、等待作者或完成。 |
| 网络分析 | [netsci.Analyze](../internal/netsci/analyze.go) · [network_experiment.go](../internal/workbench/network_experiment.go) | 计算包只依赖 Go 标准库。预览、单独实验与论文基线复用算法。工作台负责工作区版本、文件摘要、绘图、导出和保存。 |
| 前端 | [WorkflowPanel](../web/src/WorkflowPanel.tsx) · [useWorkflowSession](../web/src/useWorkflowSession.ts) · [workflowPlan](../web/src/workflowPlan.ts) | 分区按需加载。会话管理刷新和请求重试，计划函数计算顺序、剩余步骤和可选范围，界面按需显示设置、进度、稿件及成果。 |
| 对话建议 | [turn_workflow.go](../internal/workbench/turn_workflow.go) | 从同一轮读取可达步骤，过滤已选跳过项。确认时比对运行编号、版本与范围，防止陈旧建议推进新流程。 |

## 失败与恢复

| 界面或接口状态 | 可执行的下一步 |
| --- | --- |
| 请求超时或连接中断 | 先刷新。若运行状态未变，重试会沿用请求编号。若已经推进，核对最新成果。相同请求编号换参数会收到冲突。 |
| `RANGE_COMPLETED` | 当前区间完成，可选择新的终点。未配置模型时，先选择不包含模型步骤的连续范围，或在可验收的步骤提供自己的稿件。 |
| `WAITING_CHECKPOINT` 或 `WAITING_TOPIC_CHOICE` | 核对上一份成果或选定候选题目，再继续。检查点保留原终点。 |
| `PAUSED`、`FAILED` 或 `INTERRUPTED` | 查看失败原因。暂停会停止当前步骤，继续时重新执行该步。已完成的步骤保留。单步失败重试默认 2 次，可在启动时设置 1 至 5 次。 |
| `STALE` | 上游重跑后，受影响的下游成果只供回看。重新计算或验收后，新的有效版本才可用于后续步骤。 |
| `WORKFLOW_HISTORICAL_ORDER` | 旧版步骤顺序在当前位置缺少硬前置条件。先下载已有成果，取消本轮，在新一轮中选择合法顺序。 |
| `IMPORTED` | 从项目归档恢复的运行可查看和下载成果。需要执行时另启新一轮。 |

### 智能暂停与协同档位

在自动托管模式下，门禁修补用尽、核心主张被推翻、连续两轮评审分数停滞或回落、模型调用量达到预算的 90% 都可能触发智能暂停。先检查触发原因，再确认协同档位。确认只清除提示，继续执行仍需单独操作。普通检查点和区间终点保留原本的确认要求。

工作台根据项目事件序号读取最新的档位确认或智能暂停。暂停原因与工作流状态在同一笔 SQLite 事务中写入，工作区一致性备份会保留这些记录。旧项目尚无这两类新版事件时，继续读取原有的 `project-hitl/<项目编号>.json`。若需要把旧设置纳入备份，请在备份前核对并重新确认档位。切回旧版程序时也请重新检查档位，旧版只读取原有文件。

### 步骤依赖与软件材料

可选项只有在模板声明为可选时才可省略。真实源码文件可供软件登记步骤直接整理程序材料。压缩包需要先在材料步骤中确认包含可用源码，只有说明文档的压缩包仍需生成示例。旧版运行缺少压缩包检查结果时，重新运行材料步骤后再判断。

## 数据边界

| 载体 | 保留内容 | 注意事项 |
| --- | --- | --- |
| 本机实验 ZIP | Markdown、SVG、CSV 和 `manifest.json`，含参数、输入版本、摘要和输出大小 | 不含原始边表。报告保留项目内文件路径。复算时需要相同原件和参数。 |
| 单项目 ZIP | 项目资料、工作区文件及成功成果。新版保留自定义顺序、失效标记和可用的网络基线数值结果 | 归档中的数值结果按大小、摘要和对应报告校验，导入后可重建 CSV 和 SVG。旧包缺少数值时只保留原有报告。建议用同版或兼容新版导入。 |
| 工作区一致性备份 | 工作区数据库和对象库 | 迁移整个工作区时使用。先在独立目录中验证副本。 |
| 执行轨迹 | 受控的步骤、事件类型、次序等元数据 | 浏览器最多回看 500 条。旧日志回放读取文件尾部最多 8 MiB，并在输出前过滤原文。既有日志文件未重写，分享旧目录前请单独检查。 |

数据库仍使用 SQLite v73。旧归档若缺少失效标记，同一步存在多个版本时沿用最后一个版本，无法推断导出前未记录的失效信息。

## 开发与验证

在仓库根目录运行 `node scripts/verify.mjs`。它会构建嵌入式程序并通过临时回环服务检查实验、验收和重复请求。[验证说明](./verification.md)列出了环境要求和可选组件。

新增或调整步骤时，先更新定义及硬依赖，再用[图与模板契约测试](../internal/workbench/workflow_plan_test.go)、[状态变更测试](../internal/workbench/workflow_transition_test.go)、[离线整轮测试](../internal/workbench/workflow_offline_test.go)与[前端计划测试](../web/tests/workflow-plan.test.mjs)核对。若历史序号会改变，为新流程保留独立版本。
