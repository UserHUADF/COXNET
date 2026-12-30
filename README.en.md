<div align="center">

<img src="./docs/assets/provena-logo.png" width="96" alt="Provena Logo" />

# COXNET · Provena

**A local-first, evidence-traceable, BYO-model web workbench for end-to-end academic research**

<p>
  <a href="./README.md">简体中文</a> · <strong>English</strong>
</p>

<p>
  <img alt="Go 1.26+" src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="React 19" src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=black" />
  <img alt="Vite 8" src="https://img.shields.io/badge/Vite-8-646CFF?style=flat-square&logo=vite&logoColor=white" />
  <img alt="SQLite WAL v73" src="https://img.shields.io/badge/SQLite-WAL%20v73-003B57?style=flat-square&logo=sqlite&logoColor=white" />
  <img alt="Local-First" src="https://img.shields.io/badge/Architecture-Local--First%20Single%20Binary-9B4F1F?style=flat-square" />
  <img alt="BYO Model" src="https://img.shields.io/badge/Models-BYO%20OpenAI--Compatible-2E7D32?style=flat-square" />
</p>

<p>
  <a href="#highlights">Highlights</a> ·
  <a href="#running-network-experiments">Network experiments</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#feature-overview">Feature Overview</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#backup--operations">Backup &amp; Ops</a> ·
  <a href="./docs/acceptance.md">Acceptance Ledger</a>
</p>

</div>

---

**COXNET** is the repository for **Provena**, a **local-first web workbench** for academic researchers, graduate students, lab engineers, and modeling and data competition teams. A single executable (about 25.4 MiB on Windows x64) includes the frontend and PDF.js assets. Local SQLite (WAL, schema v73) and a SHA-256 content-addressed object store support offline browsing, resumable workflows and verifiable ZIP backups.

**Try a network experiment without a model.** [Start the workbench](#quick-start), create a Complex Network Paper project, then choose **Load example** and **Run local experiment**. [Check the expected results](#running-network-experiments). You can also complete the 15 steps with your own Markdown or connect a model to assist with writing.

To explore a complete example in Chinese, run `node scripts/verify.mjs --example`. Open **New Project → Import ZIP** and select `dist/COXNET-example-project.zip` without extracting it. Preview and import it as a new project. Compare the curves in step 5 with the table in step 14. Step 15 flags the missing references because the example uses synthetic data and has no verified external sources.

---

## Screenshots

<table>
  <tr>
    <td width="50%">
      <img src="./docs/assets/workbench-home-light.png" alt="Home and research template gallery (Sky Celadon Light Theme)" />
      <p align="center"><sub><strong>Home &amp; Template Gallery</strong> · Sky-celadon gradients, colourful meteor shower in the top bar, 3 creation modes</sub></p>
    </td>
    <td width="50%">
      <img src="./docs/assets/workbench-project-copilot.png" alt="Three-Pane Project Workspace with Docked AI Copilot" />
      <p align="center"><sub><strong>Three-Pane Domain Workspace</strong> · 8 pill-style domain tabs + docked right-hand AI Copilot</sub></p>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="./docs/assets/workbench-manuscript-dark.png" alt="Deep-Sea Dark Mode Manuscript Workspace" />
      <p align="center"><sub><strong>Deep-Sea Dark Mode</strong> · Manuscript editing, batch version restore &amp; edit history</sub></p>
    </td>
    <td width="50%">
      <img src="./docs/assets/workbench-system-components.png" alt="System Settings and Local External Component Checks" />
      <p align="center"><sub><strong>System &amp; Environment</strong> · Model connection, compute nodes, workspace backup &amp; one-click component check (PDF.js / Word / XeLaTeX / WPS / Python)</sub></p>
    </td>
  </tr>
</table>

---

## Highlights

- **Modern Three-Pane Desktop-Grade UI**: Inspired by Linear, Notion, and Cursor—featuring a collapsible left project/system navigation rail, a streamlined breadcrumb topbar with notification popover, **8 structured project domain tabs** (Overview, Workflow, Manuscripts, Materials, Lab & Survey, Diagrams & Output, Conversation, Settings), and a toggleable **right-hand docked AI Copilot split pane**. Ships with full **Light / Obsidian Dark / System** theming and instant **Chinese (`zh-CN`) / English (`en`)** switching.
- **22 Research Templates & 18 Ordered Workflows**: Covers Freeform Research, Full Research Pipeline, Complex Network Paper, Topic Selection, Thesis Proposal, Literature Review, Paper Writing, Chinese Academic Paper, Humanities Paper, Degree Thesis, Draft from Existing Materials, Course Paper, Course Report, Experiment Plan, Market Research, Interactive Survey, Math Modeling Contests (with **22 built-in 2026 contest specs**), Big Data Contests, Software Copyright Filing, Patent Disclosure, Multi-Round Review, and Engineering Projects.
- **End-to-End SHA-256 Evidence Traceability**: Every uploaded material, manuscript revision, Crossref DOI citation, PDF page quote, Word excerpt, statistical report, and workflow artifact is pinned by `versionId` and SHA-256 digest. When upstream CSVs or PDFs change, the Research Memory panel and Staged Manuscript Check automatically flag affected claims and mismatched numbers.
- **Pure-Go High-Precision Statistics Suite**: Zero-dependency local statistical analysis covering descriptive stats, weighted means & cross-tabs, Cronbach's α (weighted & unweighted), OLS & WLS regression, KMO/Bartlett & Varimax EFA, Kano, PSM price sensitivity, Conjoint analysis, CFA, SEM path modeling with covariance fit indices (χ²/df, CFI, TLI, RMSEA, SRMR), and Cochran sample-size planning (verified against NumPy/SciPy to `1e-4`).
- **Publication-Grade Word & LaTeX Pipelines**: Markdown + KaTeX preview, 4 academic Word layout presets + custom institutional `.docx` template placeholder filling, real DOCX true pagination via WPS COM or LibreOffice rendered in PDF.js, and 4 deterministic LaTeX presets with restricted `xelatex` compilation (`-no-shell-escape`, exact Markdown line diagnostics, and preserved `lastGoodPdf` fallback on compile failure).
- **Portable deployment and recovery**. The Windows ZIP is **11.28 MiB**. Back up the workspace with SQLite `VACUUM INTO`, transfer a single project as a ZIP, or recover paired compute jobs after a disconnect.

---

## Complex Network Paper

1. Create a **Complex Network Paper** project with **Open network experiments without running**. The project opens in Workflow. Load the sample or select a UTF-8 CSV, TSV, TXT or .edgelist file (up to 5 MiB, 300,000 rows and 200,000 nodes). Use one edge per line, with its endpoints in the first two columns. Check direction, graph size, largest component, header detection and excluded rows in **Local preview**. Theory papers can omit the edge list.
2. Verify sources in Materials. Connect a workflow model if you want automated writing. Choose Chinese or English, describe the network, research question and target venue in the outline (up to 16 KiB in UTF-8), and optionally select up to eight completed paired comparisons. Each run fixes the file version, direction, column choices, time bin count, edge budget, up to 20 recently registered references and the selected comparisons.
3. The 15 steps pause by default after the experimental protocol and the outline. Check the network profile, literature, comparison and evidence for each claim before proceeding to section drafts, assembly, review and revision. The executor uses a separate reviewer if it can verify that the reviewer and draft models differ. Otherwise the workflow performs a self-review.
4. Download the delivery report and verify outstanding claims. Save the manuscript to the workspace for further review, Word export or LaTeX typesetting.

The network profile, experiment and delivery check run locally without consuming model calls. With no model connected, the first range defaults to the data check. For the other 12 steps, choose **Use a manuscript**, write or select a saved Markdown file, check the preview and confirm each version. Both manual and model-generated text must cite sources fixed at launch. Keep page numbers outside citation markers.

### Running network experiments

1. Create a **Complex Network Paper** project and click **Load example** in **Workflow**. The workbench saves the [synthetic edge list](./docs/assets/network-example.csv) without overwriting existing files and fills in the experiment settings.
2. Check that **Directed** is on, the weight and time columns are 3 and 4, time bins are set to 6, and the edge removal budget is 14.
3. Check that the preview shows 42 events, 15 nodes, 35 unique directed edges and total weight 396. Click **Run local experiment**.

<details>
<summary>Expected figure for this synthetic example</summary>

![Edge removal, degree-preserving null distribution and event counts over six time windows](./docs/assets/network-example.svg)

With 14 edges removed in descending weight order, the largest weak component contains 10 of the original 15 nodes. The upper-tail p in panel B tests transitivity on the undirected projection.

</details>

For your own file with `source,target,weight,time`, set Weight column to 3 and Time column to 4. Leave both blank for the original two-column static graph. Check the preview, then choose one of the following.

- **Run local experiment** works offline. **Download experiment ZIP** saves the SVG, CSV, Markdown and a manifest with settings and SHA-256 digests. The report includes the project-relative path. The raw edge list stays outside the ZIP. Download before changing inputs or leaving the page.
- **Start Workflow** stores the results at step 5. Artifact history retains earlier versions after a rerun. New project archives preserve numerical results for SVG and CSV regeneration on import. Keep separate exports for older archives that only include Markdown.

| Analysis | Protocol |
| --- | --- |
| Weighted graph | Choose distinct optional columns from 3 through 64. Sum positive finite event weights for each unique edge. Without weights, each unique edge counts once. Directed strength sums incoming and outgoing weights. |
| Time windows | Use numeric times or ISO dates and timestamps. Missing time zones default to UTC. Split the event range into 2–24 equal bins (default 6), including the left endpoint and the final right endpoint. Identical times give one bin. Keep empty bins and repeated events. Report active nodes, unique edges, weight, largest weak component and edges shared with the preceding bin. |
| Interventions | The node baseline uses initial degree on the undirected projection. On the static aggregate, remove up to the specified number of edges (default 10% rounded down, at least one). Rank once by degree product (source out-degree times target in-degree for directed edges) or by weight. Compare against 100 random permutations at equal budgets, seed 2026. Measure the largest component relative to original node count, using weak connectivity for directed graphs. Error bars show one sample SD clipped to 0–100%. |
| Null model | Preserve degrees on the undirected simple projection, ignoring weights and time. Start 100 chains at the observed graph, seed 2027. Each proposes `max(1000,20E)` double-edge swaps for E projected edges. The upper-tail p for global transitivity is (1 + samples at or above the observation) / 101. No z or p is reported without connected triples, accepted swaps or sample variation. |

Above 20,000 nodes or 100,000 valid edges only the profile and available snapshots are returned. A projected cost above 75 million swap proposals and triple checks skips the null model with an explanation. Finite chains may mix incompletely. The test does not compare removal strategies. Snapshot counts and static connectivity alone do not establish spreading dynamics or real intervention effects.

## Feature Overview

| Domain | Capabilities |
| --- | --- |
| **Projects & Memory** | Template / conversational draft / ZIP archive project creation; separate display name & research title; archive/restore & safe cascade delete preview; Research Memory summary (brief, structured experiment/script logs, cross-stage evidence chain, stale claim alerts); real-time project event stream (JSON + SSE `Last-Event-ID`). |
| **AI Collaboration** | 5 collaboration modes (Q&A Only through Auto-Advance); attach up to 4 material/Word/PDF quotes and 4 manuscript selections per turn; function-calling task cards for plans, localized edits, checks, and workflow ranges; per-project technical caps (`max_model_runs`, `max_output_tokens`). |
| **Automated Workflows** | 18 ordered multi-step workflows with launch modes, custom step reordering (hard-dependency validation), optional step skipping, restart-safe checkpoints, per-step retry budgets (1–5), range resume, single-step rerun (marks downstream stale while preserving historical downloads), manual Markdown acceptance, and `evidenceTaskIds` linking. |
| **Manuscripts & Reviews** | UTF-8 Markdown/CSV/HTML editor (4 zoom steps, full-project path search, `409` conflict draft protection, line-by-line version diff, batch version restore with pre-restore snapshots, persistent per-edit undo); 3 independent review modes: **Staged Deterministic Check** (with paired-metric numeric cross-check), **Simulated Peer Review** (targeted revision + auto-recheck), and **Multi-Round Auto-Review**. |
| **Materials & Literature** | Multi-version 64 MiB uploads; PDF.js pagination/rotation/text quotes; Word excerpts & true-paginated DOCX preview; CSV/TSV automatic PII masking (phone/ID/email/card) in previews and model context; safe ZIP/TAR.GZ listing & code/LaTeX line-numbered preview; Crossref search, DOI verification, JATS abstract cleaning, Open Access links, and BibTeX export. |
| **Compute & Surveys** | High-precision decimal paired metric comparisons (scatter/bar/line SVGs, raw row-number evidence); remote compute node (`research-compute`) with async jobs, disconnect recovery, selective artifact fetch, and cancel recovery; isolated local Python runner (`-I -B`, network disabled, bounded logs, SHA-256 publish); interactive questionnaire branching; `.csv`/`.xlsx`/`.xls`/`.sav` survey import & statistics. |
| **Diagrams, Multimodal & Tools** | Interactive flowchart canvas (SVG / 1920×1280 PNG / vector PDF); sandboxed editable HTML diagrams; BYO vision review & async AI image generation/redraw; software copyright bundles & paginated source/manual PDFs; patent disclosure Word export with embedded figures; multi-file isolated static app preview; unified ZIP bundler (up to 24 items / 32 MiB). |
| **Ops & Notifications** | Persistent in-app notification center (pagination, mark-read, deep links to task/workflow/review), tab desktop notifications, optional Service Worker + Web Push subscriptions; 6-component health check; storage telemetry, cache eviction, and atomic ZIP backup/restore. |

---

## Architecture

```mermaid
flowchart LR
    Browser["React 19 workbench · lazy-loaded panels"] -->|HTTP / SSE / Range| Server["Go server · cmd/research-agent"]
    Server --> Planner["internal/workbench · workflow state and task queue"]
    Planner --> Networks["internal/netsci · network analysis"]
    Planner --> DB["SQLite WAL (Schema v73) + SHA-256 objects"]
    Server -->|Optional Local Env| LocalTools["Optional Local Components\npython-docx · xlrd/pyreadstat · Python(-I -B)\nXeLaTeX(-no-shell-escape) · WPS/LibreOffice · TTF"]
    Server -->|HTTPS + Bearer| Compute["Remote Compute Node\n(cmd/research-compute)"]
    Server -->|HTTPS + Bearer| Models["User BYO OpenAI-Compatible API\nChat · Workflow · Review · Edit · Vision · Image"]
    Server -->|HTTPS| Crossref["Crossref Public Metadata API"]
```

---

## Quick Start

### Prerequisites

- **Go** `1.26+`
- **Node.js** `22.13+` or `24+`
- **pnpm** `10.30.3`

### Get the source

```sh
git clone https://github.com/UserHUADF/COXNET.git
cd COXNET
```

Run the following commands from the repository root. The server listens on `127.0.0.1:8080` by default.

### 1. Build Single Embedded Production Binary (Recommended)

```bash
# 1. Install frontend dependencies and build production assets
pnpm --dir web install --frozen-lockfile
pnpm --dir web run typecheck
pnpm --dir web run build

# 2. Build standalone executable with embedded Web UI & PDF.js assets
go build -tags embedweb -trimpath -ldflags "-s -w" -o ./dist/research-agent ./cmd/research-agent

# 3. Launch workbench (loopback-only by default, data stored in ./data)
./dist/research-agent --listen 127.0.0.1:8080 --data-dir ./data
```

Open **<http://127.0.0.1:8080>** in your browser. On Windows, output `./dist/research-agent.exe`. The embedded binary can be copied to any standalone folder and run without `web/dist`.

With the web dependencies installed, `node scripts/package-windows.mjs` creates `dist/COXNET-Windows-x64.zip` and a SHA-256 checksum. Extract the ZIP and run `start.cmd`. It includes the embedded application, a launcher, a [quick start guide](./docs/windows-quickstart.md), the sample CSV and file checksums.

### 2. Development Mode

```bash
# Terminal 1: Go backend (reads web/dist without -tags embedweb)
go run ./cmd/research-agent --listen 127.0.0.1:8080 --data-dir ./data

# Terminal 2: Vite frontend dev server
pnpm --dir web run dev
```

---

## Configuration

The workbench can read a model connection from the environment at startup. The corresponding temporary profile stays in memory. Saving a connection in the UI can write the API key to the local launch script when one is detected. Manually saved executor profiles use a separate local SQLite database. Keep these files private and out of version control.

### A. User-Supplied Models (OpenAI-Compatible)

| Environment Variable | Description | Example |
| --- | --- | --- |
| `RESEARCH_MODEL_BASE_URL` | API base URL (HTTPS or loopback HTTP) | `https://api.example.com/v1` |
| `RESEARCH_MODEL_API_KEY` | API bearer token for the model service | `YOUR_API_KEY` |
| `RESEARCH_MODEL_NAME` | Default global model (streaming Chat Completions) | `gpt-6.2-sol` |
| `RESEARCH_MODEL_REASONING_EFFORT` | Optional reasoning effort (`low`/`medium`/`high`/`max`) | `max` |
| `RESEARCH_CONVERSATION_MODEL_NAME` / `..._REASONING_EFFORT` | Alternate conversation model & effort | — |
| `RESEARCH_WORKFLOW_MODEL_NAME` / `..._REASONING_EFFORT` | Alternate workflow model & effort | — |
| `RESEARCH_WORKFLOW_MODEL_TEMPLATES` | Comma-separated template IDs defaulting to workflow model | `experiment,paper` |
| `RESEARCH_REVIEW_MODEL_NAME` / `..._REASONING_EFFORT` | Dedicated peer-review & auto-review model | — |
| `RESEARCH_EDIT_MODEL_NAME` / `..._REASONING_EFFORT` | Dedicated selection & targeted revision model | — |
| `RESEARCH_VISION_MODEL_NAME` / `..._REASONING_EFFORT` | Dedicated vision model for image review | `gpt-6.2-sol` |
| `RESEARCH_IMAGE_MODEL_NAME` / `RESEARCH_IMAGE_MODEL_QUALITY` | Image generation model & quality (`auto`) | `gpt-image-2.6-sunburst` |

### B. Optional Local External Components

| Environment Variable | Capability Unlocked | Requirements |
| --- | --- | --- |
| `RESEARCH_WORD_PYTHON` | Word layout presets, `.docx` template filling & patent figure Word export | Python venv with [requirements.txt](./internal/wordexport/requirements.txt) (`python-docx`, `Pillow`) |
| `RESEARCH_SURVEY_PYTHON` | Isolated `.xls` & `.sav` survey conversion (falls back to `RESEARCH_SCRIPT_PYTHON`) | Python venv with `xlrd` / `pyreadstat` |
| `RESEARCH_SCRIPT_PYTHON` | Restricted local Python sandbox (`-I -B`, no network, bounded logs) | Absolute path to Python 3 executable |
| `RESEARCH_PDF_FONT` | Software copyright paginated PDF & flowchart vector PDF export | Local CJK TrueType font path (e.g. `simhei.ttf` / `NotoSansSC`) |
| `RESEARCH_LATEX_BIN` | Restricted LaTeX PDF compilation (`-no-shell-escape`, 30s timeout, `lastGoodPdf`) | Absolute path to `xelatex` / `lualatex` / `pdflatex` |
| `RESEARCH_DOCX_RENDERER` | True-paginated DOCX rendering in PDF.js | `wps-com` (Windows WPS/Word COM) or path to LibreOffice `soffice` |

### C. Remote Compute Node & Web Push (Optional)

| Environment Variable | Description |
| --- | --- |
| `RESEARCH_COMPUTE_NODE_URL` | Remote paired compute node URL (HTTPS remotely, HTTP on loopback) |
| `RESEARCH_COMPUTE_NODE_TOKEN` | Bearer token for `cmd/research-compute` |
| `RESEARCH_WEBPUSH_PUBLIC_KEY` / `..._PRIVATE_KEY` / `..._SUBJECT` | Web Push VAPID keys & subject (private key is never exposed to browsers) |

```bash
go build -o ./dist/research-compute ./cmd/research-compute
RESEARCH_COMPUTE_NODE_TOKEN="your-strong-random-token" \
  ./dist/research-compute --listen 127.0.0.1:8081 --data-dir ./compute-data --name "Paired Compute Node"
```

---

## Backup & Operations

- **6-Component Health Check**: Open **System → Components** in the bottom-left sidebar and run a check to verify PDF.js assets, Word export, Software PDF font, LaTeX compiler, Restricted Python, and DOCX true pagination without exposing host paths.
- **Consistent Workspace Backup**: Open **System → Workspace Backup** to download an atomic SQLite `VACUUM INTO` snapshot + SHA-256 object store ZIP.
- **CLI Restore to New Directory**:

```bash
./dist/research-agent --restore ./research-workspace.zip --data-dir ./restored-data
./dist/research-agent --listen 127.0.0.1:8080 --data-dir ./restored-data
```

### Measured Single-Binary Performance (Windows x64)

Measured on December 30, 2026 in a temporary directory using schema v73. See the [benchmark details](./docs/acceptance.md#本机包实测) or run `node scripts/benchmark.mjs` after building the embedded executable.

| Metric | Measured | Target Budget |
| --- | ---: | ---: |
| Embedded executable | **25.40 MiB** (portable ZIP 11.28 MiB) | ≤ 60 MiB |
| Initial HTML, entry script, module preloads and CSS, gzipped separately | **116.04 KiB** | ≤ 450 KiB |
| Empty database to `/api/v1/health` 200 (P95) | **264.33 ms** (existing database 104.36 ms) | ≤ 3,000 ms |
| Local API latency (60 requests, P95) | **10.10 ms** | ≤ 300 ms |
| Idle process working set | **18.56 MiB** | ≤ 128 MiB |

---

## Testing & Project Structure

Run the [verification pipeline](./docs/verification.md) from the repository root. It checks both codebases, embeds the Web build, starts a temporary server and exercises the network experiment and manuscript acceptance with no model credentials.

```sh
node scripts/verify.mjs
```

```text
COXNET/
├── cmd/
│   ├── research-agent/        # Standalone workbench server (-tags embedweb)
│   └── research-compute/      # Standalone remote paired compute node
├── internal/
│   ├── ccswitch/              # Local provider profiles
│   ├── executor/              # Model adapters, routing and sandboxed runs
│   ├── inference/             # OpenAI-compatible streaming, tools, vision & image client
│   ├── literature/            # Crossref search, DOI verification, JATS cleaning & BibTeX
│   ├── netsci/                # Standard-library network parsing, statistics, baselines and null models
│   ├── survey/                # Pure-Go survey & advanced stats (WLS/EFA/Kano/PSM/CFA/SEM)
│   ├── wordexport/            # python-docx presets, .docx templates & patent figures
│   ├── wordread/              # Pure-Go DOCX/DOTX text, table & page-break reader
│   └── workbench/             # SQLite schema v73 store, workflows, manuscripts, reviews, sandbox & API
├── web/                       # React 19 + TypeScript + Vite 8 three-pane UI & OKLCH tokens
├── scripts/                   # Local and CI verification, offline workflow smoke test
├── docs/                      # Acceptance ledger, feature specs & UI screenshots
├── PRODUCT.md                 # Product strategy & design principles
└── DESIGN.md                  # OKLCH color, typography, layout & component specifications
```

### Documentation

- [Workflow architecture and recovery](./docs/workflow-architecture.md) · [Verification](./docs/verification.md)
- [Acceptance Ledger & Benchmarks](./docs/acceptance.md)
- [Product Strategy (PRODUCT.md)](./PRODUCT.md) · [Design System (DESIGN.md)](./DESIGN.md)
- [Restricted Local Script Spec](./docs/restricted-script.md)
- [Interactive Questionnaire & Survey Guide](./docs/questionnaire.md)
- [Software Copyright Filing & Font Setup](./docs/software-registration.md)
- [Patent Disclosure & Embedded Figures](./docs/patent-disclosure.md)
- [Engineering Static Preview Guide](./docs/engineering-preview.md)
