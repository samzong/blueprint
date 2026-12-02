[English](README.md) | 简体中文

# blueprint

Blueprint 把对话里的需求变成可预览、可部署的 Artifact。一个 Artifact 就是一个由 Blueprint 管理的产物项目。
CLI 负责创建、编译、结构检查、预览、部署和项目元数据；随包提供的 Agent Skill 指导编程 Agent 选型、调研、写作、升级和检查实际页面。

## 示例

下面的链接可以直接打开对应 Preset 的在线 Artifact。

| Pitch | Briefing | Archive（Win 98） |
| --- | --- | --- |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo archive](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `pitch` | [Blueprint](https://github.com/samzong/blueprint) · `briefing` | [Mosoo](https://github.com/langgenius/mosoo) · `archive` |

## 安装

使用 Homebrew：

```bash
brew tap samzong/tap && brew trust samzong/tap && brew install blueprint
```

Homebrew 会一并安装 Node.js、`gofs` 和 Wrangler。已有 Node.js 22 或更高版本，也可以用 npm：

```bash
npm install -g @samzong/blueprint
```

两种方式都会安装正式命令 `blueprint` 和缩写 `bp`。
静态预览优先使用 `gofs`；没有 `gofs` 时，Blueprint 自动启用内置的只读 HTTP 服务，监听 `127.0.0.1`。
`dossier` 和 `prototype-full` 还需要 `pnpm`；系统有 Corepack 时可运行 `corepack enable`。
部署需要 Wrangler 4 或更高版本，可用 `npm install -g wrangler` 安装。本地预览不需要登录 Cloudflare。

再为编程 Agent 安装 Skill：

```bash
blueprint skill install --yes
blueprint --version
blueprint --help
```

安装器会识别支持的 Agent，并保护已有的非托管文件。自动识别无法确定目标时，用 `--agent <id>` 指定当前 Agent。
作用域、预演和覆盖选项见 `blueprint skill install --help`。
也可以把下面这段话直接发给 Agent：

```text
为当前 Agent 安装 Blueprint 和随包提供的 Skill。如果有 brew，运行 brew tap samzong/tap && brew trust samzong/tap && brew install blueprint；否则先确认 Node.js 版本至少为 22，再运行 npm install -g @samzong/blueprint。然后运行 blueprint skill install --yes 和 blueprint --version。如果自动识别无法确定 Agent，用 --agent 指定当前 Agent。
```

## 快速开始

### 配合编程 Agent

安装完成后，选一条需求直接发给 Agent。Agent 会选择 Preset、写源文件，再调用 CLI。
先看本地预览，满意后再要求发布。

- “用 Blueprint 把附件里的销售数据做成 HTML 仪表盘，放在 `.local/sales-report`。展示趋势，解释主要变化，并打开本地预览。”
- “用 Blueprint 梳理当前仓库的架构，放在 `.local/system-map`。沿实际代码确认系统边界，画出架构图，再打开预览。”
- “用 Blueprint 为这个项目做六页演示文稿，放在 `.local/project-talk`。使用 `paper-mint` Theme，补充演讲备注，并打开预览。”

已有页面时，可以说：“在浏览器里预览 `.local/sales-report`。”
审阅后再说：“把 `.local/sales-report` 部署出去，并开启密码保护。”
部署使用你的 Cloudflare 账号，需要先完成下文的登录和账号设置。

### 从终端使用

这些 Preset 可以在空目录里生成起始文件：`html`、`prototype-lite`、`prototype-full`、`progress`、`dossier`。
例如：

```bash
blueprint create html .local/demo
blueprint check .local/demo
blueprint preview .local/demo --open
```

创建后编辑起始文件，加入实际内容。预览会一直占用前台，直到按 Ctrl+C（`SIGINT`）或收到 `SIGTERM`。
`--open` 会打开系统默认浏览器；打开失败时，手动访问终端打印的 URL。
在仓库内用 `.local/` 存放 Artifact 时，把 `.local/` 加入 Git 忽略规则。

下面这些 Preset 需要先由 Agent 写好源文件，再通过 `create` 编译：

| Preset | 必需源文件 |
| --- | --- |
| `architecture` | `src/diagram.svg` |
| `pitch` | `src/pitch.json`、`src/sections.html` |
| `briefing` | `src/briefing.json`、`src/slides.html` |
| `slides` | `src/slides.json` |
| `archive` | `src/archive.json`、`src/docs/` |

在空目录里运行这些 Preset 的 `create`，CLI 会列出缺少的源文件，并引导使用 Skill。
Agent 写好源文件后，依次运行 `blueprint create <preset> <output>`、`blueprint check <output>`、`blueprint preview <output> --open`。

`dossier` 和 `prototype-full` 在预览前需要安装项目依赖：

```bash
blueprint create dossier .local/research
pnpm --dir .local/research install
blueprint preview .local/research --open
```

## Preset

Preset 定义 Artifact 的交付契约；Theme 定义这个契约内可复用的视觉语言。
一个主题内容或页面布局本身不会成为新的 Preset 或 Theme。术语和职责见 [CONTEXT.md](CONTEXT.md)。

| Preset | 产物 | Theme |
| --- | --- | --- |
| `html` | Agent 编写的 HTML 仪表盘、报告或交互工具 | 可选本地用户 Theme，或 HTML workbench 基线 |
| `architecture` | Agent 绘制的 SVG，带 HTML 审阅界面和 SVG/PNG 导出 | 按实际项目组织画面 |
| `pitch` | 编译后的单文件叙事页面 | 共享设计系统和固定 Preset 基线 |
| `briefing` | 编译后的单文件幻灯片 | 固定 `briefing` Theme |
| `slides` | Reveal.js 演示文稿，可带品牌、多语言控件和演讲备注 | `paper-mint` 或 `dify-x` Theme |
| `progress` | 从 JSON 编译的进度页 | 共享设计系统，固定桌面布局 |
| `archive` | Markdown 阅读器，支持全文搜索和相对 Markdown 链接跳转 | 固定 `win98-web` Theme |
| `prototype-lite` | 单文件 React 原型 | 基于共享设计系统定制 |
| `prototype-full` | Vite + React + TypeScript 原型 | 基于共享设计系统定制 |
| `dossier` | 可持续维护的 Vite + React + TypeScript 报告 | 按 Artifact 定制，保留实体颜色策略 |

画架构图时，Agent 先检查系统，再直接编写完整的 `src/diagram.svg`。
Blueprint 为同一张图生成 HTML 审阅界面，并导出 SVG 或 PNG。无需手工提供节点、坐标或布局 JSON。

```bash
blueprint export .local/system-map --format svg
blueprint export .local/system-map --format png
```

只有明确需要进度页时才创建 `progress`。
每次状态或待决事项变化后，更新 `src/progress.json` 和 `updated_at`，再运行 `create`、`check`。
`check` 检查 `data-blueprint-preset="progress"` 标记和 JSON schema，不会重新编译页面。详见 [progress 契约](skill/blueprint/references/preset-progress.md)。

### HTML 与本地用户 Theme

用 `blueprint create html <output>` 起步，再编写 `index.html` 和本地资源。
CLI 不注入 Theme、字体、导航控件或框架。没有用户 Theme 或其他视觉要求时，Skill 使用 [HTML workbench](skill/blueprint/references/html-workbench.md) 基线。
重复 `create` 会保留内容、项目身份和已记录的 Theme；只有传入 `--theme <id>` 或 `--no-theme` 才改变 Theme。
对已有 `index.html` 的非空目录运行 `blueprint create html <dir>`，会保留现有文件并补充托管信息。

可复用的 `html` Theme 存放在 `$BLUEPRINT_CONFIG_DIR/themes/<id>/`，默认位置是 `~/.config/blueprint/themes/<id>/`。
只需提供 `STYLE.md`；可选的 `theme.json` 记录模式、描述、调色板和本地品牌信息。
完整格式和对比度规则见[用户 Theme](skill/blueprint/references/user-themes.md)。

```bash
blueprint theme list
blueprint theme check my-theme
blueprint theme use my-theme
blueprint create html .local/report --theme my-theme
blueprint create html .local/plain --no-theme
blueprint theme use --clear
```

应用 Theme 时，Blueprint 将受控文件复制到 `<output>/.blueprint/theme/`，并在 `.blueprint.json` 记录 Theme ID 和摘要。
`blueprint check` 检查这份快照，部署时不发布隐藏的 `.blueprint/` 文件。
Blueprint 只读取用户配置目录中的 Theme，不从项目仓库里自动发现 Theme。

### 页面验收与图表筛查

`blueprint check` 证明结构符合要求，不证明视觉质量或事实仍然有效。
交付 `html` 或原型前，Agent 要按[渲染验收](skill/blueprint/references/rendered-acceptance.md)检查宽窄视口、控件、键盘操作、控制台和截图。
原型还要跑通选定流程的失败与恢复。宿主没有浏览器自动化时，Agent 打开手动预览，并明确报告渲染验收未验证。

图表遵循[图表方法](skill/blueprint/references/chart-method.md)和[图表验证](skill/blueprint/references/chart-verification.md)。数值筛查单独运行：

```bash
blueprint palette check '#243078,#c07818,#1890f0,#903018,#606090' --mode light --json
```

分类颜色筛查使用 OKLab、Machado 色觉模拟和背景对比度比较颜色对。
按实际用途传入 `--kind sequential|diverging|status|mark|text`，用 `--surface '#hex'` 指定实际背景。
FAIL 返回非零退出码，包含需要补偿措施的情况。PASS 只代表数值规则通过，不等于图表无障碍或视觉验收通过，也不改变 `blueprint check` 的行为。

## 发现与预览已有 Artifact

`blueprint list` 查找当前目录下的项目；`--root <path>` 指定其他目录，`--deployed` 仅列部署记录，`--json` 输出机器可读结果。
每次成功的 `create` 都会写入 `.blueprint.json`，记录项目身份、入口、Preset、版本标记和已有部署。
重新编译会保留项目身份与部署记录；只有升级验证通过后，Skill 才推进 `createdWith`。

`blueprint preview <file.html> --open` 会把非托管单文件隔离到临时目录，默认不暴露同目录下的其他文件。
如需相对资源，可传安全的 `--root <dir>`，或预览专用目录。`--root` 拒绝 `$HOME`、`/`、`~/Downloads` 等宽泛目录。
HTML 带本地相对资源时，把 HTML 和资源一起移入专用文件夹，再预览该文件夹。

## 部署

部署需要 Wrangler 4 或更高版本及 Cloudflare 账号。未安装 Wrangler 时，运行 `npm install -g wrangler`。
交互式登录用 `wrangler login`；CI 或 Agent 环境则设置 `CLOUDFLARE_API_TOKEN`。
缺少认证时，Blueprint 会停止并给出登录或 token 指引。
新账号还需要在 [Cloudflare 控制台](https://dash.cloudflare.com/?to=/:account/workers-and-pages)一次性注册 `workers.dev` 子域名。

审阅预览后，指定目标部署：

```bash
blueprint deploy .local/demo --name repo-task
blueprint deploy ~/Downloads/artifact.html
blueprint deploy ./exported-site --no-track
blueprint deploy --project demo
```

在项目目录外直接运行 `blueprint deploy`，交互式 TTY 会要求选择 Artifact。
非交互环境必须传目标路径或 `--project <name>`。在托管项目目录内，直接运行 `deploy` 则使用当前项目。

`dossier` 和 `prototype-full` 先构建，再直接部署项目根目录。Blueprint 会发布其中的 `dist`：

```bash
pnpm --dir .local/research install
pnpm --dir .local/research build
blueprint deploy .local/research
```

托管项目通过 Cloudflare Workers Static Assets 发布，验证 URL 后记录部署。
非托管单个 `.html` 文件不会写 manifest，并拒绝 `file://` URL 和未打包的相对资源。
带相对资源时，把 HTML 命名为 `index.html`，与资源放在同一个专用目录，再部署该目录。
非托管目录首次部署后会写入 `.blueprint.json`；传 `--no-track` 则不写入。有 `.git` 的目录必须传 `--allow-repo` 或 `--no-track`。
目录部署拒绝宽泛路径、符号链接和超过 25 MiB 的单个资源，跳过点文件与 `node_modules`。私人工作笔记放在 Artifact 站点根目录之外。

### 密码保护

用 `blueprint deploy <target> --protect` 开启 HTTP basic auth。
Blueprint 生成 `viewer` 凭据，写入 Worker secrets，并以 `0600` 权限保存到本地文件。
路径是 `$BLUEPRINT_STATE_DIR/credentials.json`，未设置时为 `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json`，按 `${accountId}:${workerName}` 保存。
manifest 只记录 `protected: true`。旧 manifest 中的明文凭据会在部署时迁移到本地文件。

重新部署时，Blueprint 自动继承 `deployment.protected: true` 或本地已存凭据所代表的保护状态，不会再次打印复用的密码。
如果部署记录标记为受保护，但本地凭据缺失，Blueprint 会停止。需要生成新密码时，传 `--protect --rotate-credentials`。
非托管单文件和 `--no-track` 目标仅在同一个本地状态目录有凭据时继承保护。换到没有凭据的新机器后，需要重新传 `--protect`。

只有显式传 `--public` 才移除 HTTP basic auth 并删除本地已存凭据。
`--public` 不能与 `--protect` 或 `--rotate-credentials` 同用。单纯省略 `--protect` 不会移除继承的保护。

通常不需要 `--account`。Blueprint 会使用已记录的账号、`CLOUDFLARE_ACCOUNT_ID` 或唯一可用账号。
Skill 在 Git 仓库内采用 `<repo-name>-<task-name>` 作为 Worker 名称，其他位置使用 `<task-name>`。

## 开发

包支持 Node.js 22 或更高版本。CI 使用 Node.js 24 和 pnpm 10。
使用仓库的 pnpm 工具链：

```bash
pnpm install --frozen-lockfile
pnpm check
npm pack
```

CI 还会创建、安装并构建一个 `dossier` Artifact。`npm pack` 构建用于 GitHub Release 的包，包含 CLI 和 Agent Skill。

## 致谢

- [gofs](https://github.com/samzong/gofs)：可用时提供本地静态预览
- [@kitup/sdk](https://github.com/lathe-cli/kitup)：安装 Agent Skill
- [resvg-js](https://github.com/thx/resvg-js)：SVG 转 PNG
- [Wrangler](https://github.com/cloudflare/workers-sdk/tree/main/packages/wrangler) 和 [Cloudflare Workers](https://developers.cloudflare.com/workers/)：部署

## 许可证

[MIT](LICENSE)
