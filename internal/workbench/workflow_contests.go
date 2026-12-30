package workbench

const defaultMathModelingContestID = "cumcm"

type mathModelingContest struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Language   string   `json:"language"`
	RuleYear   int      `json:"ruleYear"`
	VerifiedAt string   `json:"verifiedAt"`
	Reminders  []string `json:"reminders"`
}

var mathModelingContests = []mathModelingContest{
	{
		ID: "cumcm", Name: "全国大学生数学建模竞赛（国赛 CUMCM）", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"独立摘要页原则上不超过 1 页", "需按赛区要求提交承诺书与编号专用页", "正文一般控制在 20 页以内并隐去参赛者身份信息", "附可复现程序代码与结果支撑材料"},
	},
	{
		ID: "mcm_icm", Name: "美国大学生数学建模竞赛（美赛 MCM/ICM）", Language: "en", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"首页为英文 Summary Sheet（不超过 1 页）", "总页数上限 25 页（含摘要、正文、图表与参考文献，不含 AI 使用报告）", "须按当年指南附上 AI Use Report", "严格匿名并核对控制号（Team Control Number）"},
	},
	{
		ID: "huawei_cup", Name: "“华为杯”中国研究生数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"独立中文摘要与关键词", "完整呈现数学推导、算法复杂度与灵敏度分析", "按题号提交正文 PDF 与支撑材料压缩包"},
	},
	{
		ID: "mathorcup", Name: "MathorCup 数学应用挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"摘要简明定量并给出各问核心指标", "突出工程实现与实际业务落地建议", "附求解程序代码与结果数据表"},
	},
	{
		ID: "apmcm_zh", Name: "亚太地区大学生数学建模竞赛（APMCM 中文）", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"独立中文摘要页且不含参赛队身份信息", "正文规范图表编号与模型检验", "附程序源码附录与支撑材料"},
	},
	{
		ID: "apmcm_en", Name: "亚太地区大学生数学建模竞赛（APMCM 英文）", Language: "en", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"英文 Summary Sheet 置首并保持匿名", "核对英文术语一致性、误差分析与灵敏度检验", "附源码附录与支撑数据说明"},
	},
	{
		ID: "stat_modeling", Name: "全国大学生统计建模大赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"明确数据来源、统计口径与方法适用前提", "需附参赛承诺书并关注正文字数及查重要求", "提供原始数据说明与完整统计分析代码"},
	},
	{
		ID: "teddy_cup", Name: "“泰迪杯”数据挖掘挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"完整记录数据预处理、特征构建与交叉验证指标", "按赛题规定格式导出结果文件", "提交可运行代码包、环境说明及报告 PDF"},
	},
	{
		ID: "tipdm_cert", Name: "认证杯数学中国数学建模网络挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"摘要逐问列明建模方法与核心结论", "充分说明开放性假设的合理性与模型推广价值", "匿名排版并附程序代码"},
	},
	{
		ID: "huazhong_cup", Name: "华中杯大学生数学建模挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"匿名格式提交论文", "摘要突出量化结论与检验结果", "附完整算法代码与计算结果支撑文件"},
	},
	{
		ID: "huadong_cup", Name: "华东杯大学生数学建模邀请赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"中文摘要简明准确并含模型优缺点评述", "注重数值求解验证与图表规范", "附程序源码支撑材料"},
	},
	{
		ID: "may_day_cup", Name: "五一数学建模竞赛（五一杯）", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"集中赛制下逐问分节作答、结论清晰可查", "摘要控制在 1 页内并给出关键数值结果", "附可执行源码与附件结果表"},
	},
	{
		ID: "shuwei_cup", Name: "数维杯大学生数学建模挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"中文匿名论文，核对参赛编号位置", "摘要涵盖各问模型、算法与量化结果", "打包提交支撑材料与程序代码"},
	},
	{
		ID: "zhongqing_cup", Name: "中青杯全国大学生数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"摘要完整概括建模思路与结果", "规范符号说明、图表题注与参考文献", "附求解代码附录"},
	},
	{
		ID: "yangtze_delta", Name: "长三角高校数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"结合区域实际背景论证假设合理性", "强化误差检验与方案对比分析", "匿名提交论文正文与支撑附件"},
	},
	{
		ID: "diangong_cup", Name: "“电工杯”全国大学生电工数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"贴合电力能源与工程优化约束条件", "给出定量求解指标与参数灵敏度检验", "附可复现求解程序源码"},
	},
	{
		ID: "shenzhen_cup", Name: "深圳杯数学建模挑战赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"面向开放式行业课题，充分说明调研与数据依据", "突出方案可行性评估与多阶段答辩材料准备", "附代码与计算复现说明"},
	},
	{
		ID: "huashu_cup", Name: "华数杯全国大学生数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"摘要突出核心量化结论", "严格匿名排版并核对页码与目录", "附完整算法代码与运行结果附件"},
	},
	{
		ID: "tianfu_cup", Name: "天府杯全国大学生数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"规范摘要、模型假设与符号表", "验证模型稳健性与边界情形", "按赛题要求提交论文与支撑附件"},
	},
	{
		ID: "northeast_liaoning", Name: "东三省/辽宁省大学生数学建模竞赛", Language: "zh", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"省赛匿名排版，摘要页不超过 1 页", "包含清晰符号说明、算法步骤与误差检验", "附程序代码支撑材料"},
	},
	{
		ID: "mini_mcm", Name: "小美赛（美赛模拟赛 / 地区英文数模模拟赛）", Language: "en", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"参照美赛英文结构，英文 Summary Sheet 置首", "控制正文总页数并规范英文图表与引用", "附求解代码与灵敏度分析"},
	},
	{
		ID: "shuwei_intl", Name: "数维杯国际大学生数学建模挑战赛", Language: "en", RuleYear: 2026, VerifiedAt: "2026-01",
		Reminders: []string{"英文论文匿名排版并附 Summary Sheet", "规范英文符号表、模型检验与灵敏度分析", "附英文图表说明与程序源码"},
	},
}

func mathModelingContestFor(id string) (mathModelingContest, bool) {
	for _, contest := range mathModelingContests {
		if contest.ID == id {
			copied := contest
			copied.Reminders = append([]string(nil), contest.Reminders...)
			return copied, true
		}
	}
	return mathModelingContest{}, false
}

func allMathModelingContests() []mathModelingContest {
	items := make([]mathModelingContest, len(mathModelingContests))
	for i, contest := range mathModelingContests {
		contest.Reminders = append([]string(nil), contest.Reminders...)
		items[i] = contest
	}
	return items
}
