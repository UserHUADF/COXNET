# edge-skill

复杂网络论文写作 skills，用于论文写作全程、全路线。

写论文很痛苦，但是如果我把需要重复的部分全部写成 skill 注入我的 agent，那效率不就很高了吗？有了第一篇的铺垫，那第二篇自然要提高效率，不要盲目的去写，去看，没有必要。

现在我将从零开始建立一个平台，从 skill 开始，到智能体结束，从头开始搭建一个完整的写作论文的智能体。

> 注意：本人的研究领域为复杂网络，该项目的所有内容都基于此，当前所有的内容不会考虑在其他领域的适用性。

## 目录结构

```text
edge-skill/
├── README.md
└── skills/
    ├── edge-ideation/SKILL.md         # 创新点生成与深度形式化
    ├── edge-novelty-review/SKILL.md   # 创新点独立审查
    └── edge-draft-review/SKILL.md     # 论文初稿审稿（逻辑 + 公式格式专项）
```

每个 skill 都是一个文件夹，内含带 YAML 头部（`name`、`description`）的 `SKILL.md`，遵循 Agent Skills 通用格式。

## 当前 skills

| Skill | 作用 | 输入 | 输出 |
| :--- | :--- | :--- | :--- |
| `edge-ideation` | 范式解构 → 缺口归纳 → 6–8 个候选 + R1–R5 自检 → 3 个深度形式化 | 无背景 / 具体问题 / 审查报告 | 创新点卡片 ×3 + 决策表 |
| `edge-novelty-review` | 术语脱水查重 → 自洽性 → 图系综与极小反例 → 稀疏图复杂度 → 四级终审 | 创新点卡片或自由文本 | 逐点审查 + 修订指令 + 决算表 |
| `edge-draft-review` | 以顶会普通录用标准公允审稿：逻辑闭环、章节结构、表述规范、创新点定位 + 整体逻辑与公式格式专项检查 | 论文完整初稿（文本 / .tex / .md / .docx / .pdf） | 总体评价 + 分级问题 + 逻辑核对表 + 公式勘误表 + 修改清单 |

两个 skill 通过统一的**创新点卡片**格式衔接，可以循环迭代：

```mermaid
flowchart LR
    A["edge-ideation<br/>模式 A/B 生成"] -->|创新点卡片| B["edge-novelty-review<br/>独立审查"]
    B -->|"限缩降级 / 暂缓待验<br/>+ 修订指令"| C["edge-ideation<br/>模式 C 修订"]
    C -->|修订后卡片| B
    B -->|推荐深化| D["方法推导、实验与写作<br/>（待开发）"]
    B -->|彻底否决| E["放弃"]
    D -->|论文初稿| F["edge-draft-review<br/>初稿审稿"]
    F -->|修改清单| D
```

## 使用方法

### Antigravity

- **全局可用**（所有项目）：把 `skills/` 下的两个文件夹复制到 `C:\Users\<用户名>\.gemini\config\skills\`。
- **仅当前项目可用**：复制到项目根目录的 `.agents/skills/`。

之后在对话里直接说"帮我生成复杂网络边重要性方向的创新点""审查下面这几个创新点"或"审一下这篇初稿 paper.tex"，agent 会根据 `description` 自动调用对应的 skill。

### GPT

- **ChatGPT 自定义 GPT / Project**：为每个 skill 单独建一个 GPT（或 Project），把对应 `SKILL.md` 的全文粘贴到 Instructions 中（各文件均控制在 8000 字符以内）。使用时先在"生成 GPT"中得到卡片，再把卡片粘贴给"审查 GPT"。
- **支持 Agent Skills（`SKILL.md`）格式的工具**（如 OpenAI Codex 等）：将文件夹放入该工具的 skills 目录即可。

## 路线图

- [x] 创新点生成 `edge-ideation`
- [x] 创新点审查 `edge-novelty-review`
- [ ] 选题与文献调研
- [ ] 方法形式化与理论推导
- [ ] 实验设计与代码（networkx、SIR 传播、渗流/攻击曲线）
- [ ] 结果分析与作图
- [ ] 分章节写作（Introduction / Related Work / Method / Experiments）
- [x] 论文初稿审稿 `edge-draft-review`
- [ ] 英文润色
- [ ] 审稿意见回复
- [ ] 组合为完整的论文写作智能体
