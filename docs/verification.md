# 验证本地改动

在仓库根目录运行同一条命令，适用于 Windows 和 Linux。

```sh
node scripts/verify.mjs
```

先安装 [go.mod](../go.mod) 指定的 Go 版本或更高版本，以及 [web/package.json](../web/package.json) 支持的 Node.js 和 pnpm。首次执行通常需要网络以获取 Go 模块和前端依赖。

## 检查内容

1. 在 `web/` 依照锁文件安装依赖，运行类型检查、Node 测试和 Vite 构建。该步骤会更新本地 `web/node_modules` 和 `web/dist`。
2. 在仓库根目录运行 `go vet ./...` 和 `go test -count=1 -timeout=20m ./...`，覆盖所有包。任一命令失败会立即以非零状态结束。
3. 使用 `embedweb` 编译工作台，在独立临时目录中启动，监听系统分配的 `127.0.0.1` 端口。检查健康接口、复杂网络模板的本机步骤、首页、入口脚本、预加载脚本、样式、PDF 资源版本文件和 Service Worker。静态文件逐一与本次构建结果比对。首页 HTML 和其中引用的 JS、CSS 逐文件 gzip 后合计不得超过 450 KiB。
4. 在临时服务中通过 HTTP 创建一个空项目，以内置示例检查 42 条事件、15 个节点、35 条有向边、总权重 396 和 6 个时间窗。确认 Markdown、CSV 和 SVG 均附带原件摘要。离线完成 3 个本机步骤和 12 个测试稿件的验收，重放启动、验收请求，检查运行编号、版本与成果编号。
5. 将完成的项目导出为 ZIP，预览后导入新项目。逐字节比对单独实验、论文基线、导入后重新生成的 CSV 和 SVG。
6. 记录协同档位，关闭临时服务，使用同一测试库重启。核对原工作流、只读历史、稿件摘要和协同档位。
7. 检查结束后关闭临时服务，清理临时副本和测试数据库。项目的 `data/` 和根目录的 `dist/` 保持不变。

临时服务使用隔离的环境，无需模型密钥。测试套件中的部分集成用例会根据已安装组件决定是否运行。可用 `go test -count=1 -v ./...` 查看跳过原因。验证真实的 Python 脚本执行、Word 导出和中文 PDF 时，按测试提示分别设置 `SCRIPT_RUN_TEST_PYTHON`、`WORDEXPORT_TEST_PYTHON` 和 `SOFTWARE_PDF_TEST_FONT`。

[GitHub Actions 工作流](../.github/workflows/ci.yml) 在推送、拉取请求和手动触发时分别运行 Ubuntu 与 Windows 检查。两个平台独立报告结果。Windows 还会执行便携包构建并核对 ZIP 内容。工作流只读取仓库，不发布构建产物。

## 生成可导入的教学项目

```sh
node scripts/verify.mjs --example
```

该选项执行相同验证，全部通过后另存 `dist/COXNET-example-project.zip` 和同名 `.sha256`。项目编号、文件版本号和时间由临时服务创建，每次生成的 ZIP 摘要不同。输入是仓库的[合成边表](assets/network-example.csv)，12 份[中文教学稿](../scripts/example-drafts.mjs)中的表格在保存前与本次实验 CSV 核对。脚本不读取现有工作区。

在工作台选择「新建项目」→「归档导入」→「导入项目归档（ZIP）」。直接选择示例 ZIP。预览显示 13 份文件版本、15 项工作流成果、1 份可恢复图表的基线，再点击「确认导入为新项目」。导入的运行记录只读，原始边表和稿件保留在新项目的工作区。

先在第 5 步下载 CSV，筛选 `edge_removal` 的第 1 个预算。权重最高的边 f → k 是最后五个节点与其余部分的唯一连接。删去这条边后，最大弱连通分量占比为 10/15，按度积删去第一条边时为 15/15。对照第 14 步的表 1，再查看第 15 步的文献提示。本例使用合成数据，尚无已核验的外部来源，所以工作流虽已完成，稿件核对仍显示「未验收」。

## 复测单文件程序

Windows x64 上，安装前端依赖后在仓库根目录执行以下命令。

```sh
node scripts/package-windows.mjs
node scripts/benchmark.mjs
```

第一条命令重新构建前端和 `dist/research-agent.exe`，输出经解压校验的 `dist/COXNET-Windows-x64.zip` 及其 `.sha256`。包内文件见[快速开始](windows-quickstart.md)。Linux 上先运行统一验证以生成 `web/dist`，再用以下命令构建对应平台的程序并复测。

```sh
go build -tags embedweb -buildvcs=false -trimpath -ldflags "-s -w" -o ./dist/research-agent ./cmd/research-agent
node scripts/benchmark.mjs
```

[仓库换行规则](../.gitattributes)将嵌入资源、示例 CSV 和编译输入固定为 LF，避免 Git 的 Windows 自动换行转换改变文件摘要。打包脚本单独为 `start.cmd` 和说明文件生成 CRLF，并固定 ZIP 条目的时间。复核发布包时，请使用相同的 Go、Node.js、pnpm 和依赖版本。若旧工作目录保留了先前的换行格式，可在干净检出目录或源码 ZIP 的解压目录中构建。

基准脚本把可执行文件复制到独立临时目录，每次使用随机回环端口。它测量 10 次新空库启动、10 次同一历史库重启、各 20 次建项、写稿和查询。每次重启都核对第 5 版稿件的编号和正文。输出为 JSON，时间单位为毫秒，大小单位为字节。分位数按排序后向上取整的位置计算。启动计时从创建进程开始，至健康检查返回并解析成功为止。测试不会清除操作系统文件缓存。

脚本还会统计程序启动并静置 3 秒及请求完成后的进程常驻内存，以及首页引用的静态文件体积。压缩量是逐文件使用 gzip 等级 6 的估计值，不含按需加载的面板、PDF 查看器和 API 响应。宿主机负载会影响结果，时间与内存仅作本机对比。详见[实测记录](acceptance.md#本机包实测)。
