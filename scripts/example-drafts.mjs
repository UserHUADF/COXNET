import assert from 'node:assert/strict'

// These teaching notes describe one known synthetic input. Refuse to attach
// the notes to another dataset or to results that no longer match the text.
export function exampleDrafts(input, experiment) {
  assert.equal(input.sha256, 'b60e04d7a8554059b60222c6ef49793a7a6147cf251d421e061ef17491eb6691')
  const metrics = new Map()
  for (const line of experiment.csv.trim().split(/\r?\n/)) {
    const [series, index, , , metric, value] = line.split(',')
    if (series === 'edge_removal') metrics.set(index + '/' + metric, Number(value))
  }
  for (const k of [1, 14]) {
    assert.equal(metrics.get(k + '/degree_lcc'), 1)
    assert.equal(metrics.get(k + '/weight_lcc'), 10 / 15)
  }
  assert.equal(metrics.get('1/random_lcc_mean'), 0.99)
  assert.equal(metrics.get('14/random_lcc_mean').toFixed(6), '0.849333')
  assert.equal(metrics.get('14/random_lcc_sd').toFixed(6), '0.170461')

  const title = '# 删去一条边，为什么会分出五个节点？'
  const introduction = `## 引言

在一张合成的有向图中，a 至 e、f 至 j、k 至 o 各自形成紧密的小组。点开边表，先找出连接最后一组与其他节点的边。若这条边恰好权重最大，按权重删边与按端点度积删边的结果会相同吗？

## 相关工作

本例限于内置边表的复算练习。尚未进行外部文献检索，不能据此判断方法的新颖性。`
  const methods = `## 方法

每个字母代表一个合成节点。每行表示一次由源节点指向目标节点的事件。按方向聚合同一条边的权重后，42 条记录得到 15 个节点和 35 条有向边，总权重 396。按第 4 列划分的 6 个时间窗只用于数据核对。

在全时段静态图上比较两种顺序。第一种按聚合权重降序，第二种按源节点出度与目标节点入度的乘积降序。并列时按端点标识对排序。每删一条边计一单位成本，删除后不重新排序。均匀随机对照使用种子 2026，生成 100 个无放回随机排列。

删边后保留全部节点。忽略边的方向计算连通性，用最大弱连通分量的节点数除以原始节点数 15，得到下表的比例。`
  const results = `## 结果

**表 1　相同删边数下的最大弱连通分量占比**

| 删边数 | 按权重 | 按度积 | 随机均值 |
| ---: | ---: | ---: | ---: |
| 1 | 0.666667 | 1.000000 | 0.990000 |
| 14 | 0.666667 | 1.000000 | 0.849333 |

权重最大的边是 f → k，权重为 49。它是 k 至 o 这五个节点通往其余节点的唯一连接。移除它之后，两部分各有 10 个和 5 个节点。表 1 的首行可直接用 10 ÷ 15 核对。删去 14 条边时，随机对照的样本标准差为 0.170461。`
  const discussion = `## 讨论

这张图将较高权重赋给了关键的跨组连接。权重排序先碰到了这条连接。换一种权重分配，排序与结果都可能改变。

## 局限

只使用了一张人为构造的静态图。随机对照描述排列之间的波动。零模型面板检验的是无向投影的全局传递性，不能用其 p 值判断两种删边顺序有无差异。

## 结论

在本例的两个指定预算下，按权重删边后保留的最大弱连通分量均较小。下一步可固定端点并置换权重，检查这一观察是否依赖当前权重安排。该扩展尚未执行。`
  const disclosure = `## AI 使用披露

本教学文本由 AI 编写。数值由 COXNET 在本机对合成数据计算，并由生成脚本核对。本例未调用外部写作模型或开展真实研究。

## 参考文献

本例没有登记外部来源。请查看第 15 步中保留的文献核对提醒。`
  const abstract = `## 摘要与关键词

对 15 个合成节点构成的网络进行删边练习。按权重删去第一条边后，最大弱连通分量由 15 个节点缩小至 10 个。按初始度积删去第一条边时，15 个节点仍连通。结果仅描述本例。

关键词　有向网络、弱连通性、删边、合成数据`

  return {
    question: `# 先在原表中找一条边

本例使用合成数据。若按权重删除第一条边，最大弱连通分量占比是否小于按初始度积删除第一条边？若前者大于或等于后者，则这一预期不成立。请先自行判断，再查看第 5 步。`,
    literature: `# 文献核验练习

本例没有登记文献。可用“加权网络、桥、弱连通性”和“weighted network robustness、edge removal”检索。核对候选工作是否保留全部节点、如何处理反向弧及是否每步重新排序。未核验前请保留交付核对中的提醒。`,
    protocol: `# 构网与实验方案

使用 data/network-example.csv，SHA-256 为 ${input.sha256}。开启有向网络，权重列为 3，时间列为 4，时间窗数为 6，最大删边预算为 14。

${methods}`,
    analysis: `# 按证据核对主张

| Claim ID | 主张 | 证据 | 数值与不确定性 | 适用边界 | 位置 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| C1 | 删第一条边后权重组占比较低 | 第 5 步 CSV 的 edge_removal，第 1 行预算 | 10/15 与 15/15，固定排序 | 本例静态图 | 表 1 | 已证 |
| C2 | 在其他权重分配下也成立 | 尚无置换实验 | 未测 | 重新分配权重可能改变顺序 | 讨论 | 待证 |`,
    outline: `# 阅读路线

1. 看第 1 步数据卡，在原表中找到 f → k。
2. 看第 5 步曲线和 CSV，比较删去 1 条与 14 条边的结果。
3. 对照第 13 步的核对意见阅读第 14 步修订稿。
4. 打开第 15 步，查看尚缺的文献证据。`,
    introduction: introduction.replace(/^## /, '# '),
    methods: methods.replace(/^## /, '# '),
    results: results.replace(/^## /, '# '),
    discussion: discussion.replace(/^## /, '# '),
    draft: [title, abstract, introduction, methods, results, disclosure].join('\n\n'),
    review: `# 教学稿核对意见

1. 表 1 的差异可能由跨组边权决定。请在讨论中指出替代解释，并给出尚未执行的置换方案。
2. 请说明全局传递性的零模型不能用于检验表 1 的策略差异。
3. 参考文献尚空缺。保留交付提醒，不补写虚构引用。`,
    manuscript: [title, abstract, introduction, methods, results, discussion, disclosure].join('\n\n'),
  }
}
