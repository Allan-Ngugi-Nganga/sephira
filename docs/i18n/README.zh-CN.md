# sephira

[English](../../README.md) · **简体中文** · [日本語](README.ja.md) · [Español](README.es.md)

_译自英文 README；如有差异，以英文版为准。_

[![Indexed on TensorBlock MCP Index](https://mcp-index.tensorblock.co/v1/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a/badge.svg)](https://www.tensorblock.co/mcp/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a)


[![CI](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml/badge.svg)](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](../../go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](../../LICENSE)
[![mcptry](https://mcptry.com/badge/io.github.Allan-Ngugi-Nganga/sephira)](https://mcptry.com/servers/io.github.Allan-Ngugi-Nganga/sephira)
[![Listed on mcpservers.org](https://mcpservers.org/badge.svg)](https://mcpservers.org/servers/allan-ngugi-nganga/sephira)
[![Sephira — listed on Serverdex](https://serverdex.io/brand/badge.svg)](https://serverdex.io/server/io-github-allan-ngugi-nganga-sephira?utm_source=badge)

**属于你、而不是属于你当前使用的任何 AI 应用的记忆。**

每个编码 agent 一开始都不认识你。你不得不重新解释你的技术栈、你做过的决定、今早给另一个 agent 的说明，而每个 agent 学到的东西又被锁在它自己里面。sephira 会捕获 Claude Code、Cursor、Codex、Hermes 以及其他工具已经写入磁盘的对话，把它们保存到一个本地存储中，并向任何 MCP 客户端提供按权限范围筛选后的片段，同时附带审计记录和撤销机制。

状态：**v0.18.1。** 捕获、搜索、事实、授权（OAuth 2.1 + OIDC）、负面上下文、托管账户、同步和遗忘都已端到端可用。

**网站：** <https://ngugi.work/sephira/> · **托管服务：** <https://sephira.ngugi.work> 查看[目前可用的功能](#目前可用的功能)，了解哪些已经真实可用，哪些仍只通过 fixture 测试。

## 演示

![Sephira 32 秒演示：捕获 Antigravity 的历史记录，全新的 Claude 聊天借助 search_memory 回答，读取记录会显示在 sephira audit 中](../../docs/demo.gif)

_32 秒，无声音。`sephira capture -source antigravity` 从 Google Antigravity 的对话记录中导入 1,077 个 episode；一个新的 Claude 聊天调用 `search_memory` 并据此回答；`sephira audit` 显示这次读取已被记录。想看视频？[`docs/demo.mp4`](../../docs/demo.mp4)。_

## 兼容的客户端

任何 MCP 客户端都可以使用：Claude Code、Claude Desktop、Cursor、Codex CLI、Gemini CLI、Hermes、Cline、Roo Code、Windsurf、OpenCode、Zed。

历史捕获已为十种工具实现。真实文件检查覆盖 Antigravity（28 份对话记录 → 1,063 个 episode）、Hermes（6,456 个 episode）、Claude Code（来自 `claude-code-log` 语料的真实消息文件）和 Gemini CLI（来自一个 fork 的真实聊天文件）。Codex CLI、Cursor、Cline、Roo Code、Windsurf 和 OpenCode 只经过 fixture 测试：在 issue #28 用真实文件确认之前，请把它们视为实验性功能。Claude Desktop 和 Zed 只是 MCP 客户端（不捕获历史）。

## 一分钟上手

```sh
curl -fsSL https://raw.githubusercontent.com/Allan-Ngugi-Nganga/sephira/main/scripts/install.sh | sh
sephira capture -source all -db ./sephira.db   # import what is on this machine
```

安装脚本会把最新的预编译二进制放到 `~/.local/bin`（Linux 和 macOS；设置 `INSTALL_DIR=/some/dir` 可以换到其他目录），并清除 macOS 的隔离标记。Windows 用户请从 [Releases](https://github.com/Allan-Ngugi-Nganga/sephira/releases) 下载 `sephira-windows-amd64.exe`。如果已有 Go 工具链：`go install github.com/Allan-Ngugi-Nganga/sephira/cmd/sephira@latest`。从克隆的仓库构建：`make build`（静态构建、不需要 CGO，输出到 `bin/sephira`）。

把它连接到任意 MCP 客户端——每个客户端的复制粘贴配置见 [`docs/clients.md`](../../docs/clients.md)。Claude Code（如果你从仓库构建，把 `sephira` 换成 `$PWD/bin/sephira`）：

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -- sephira mcp
```

这会授予全部五个读取范围以及 `propose`。如果要减少权限，只传客户端需要的内容，例如：

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -e SEPHIRA_SCOPES=work -- sephira mcp
```

Cursor（`mcp.json`）：

```json
{"mcpServers": {"sephira": {"command": "/abs/path/bin/sephira", "args": ["mcp"],
                            "env": {"SEPHIRA_DB": "/abs/path/sephira.db"}}}}
```

然后，在一个没有上下文的全新聊天中问：*“我正在做什么？”* agent 会调用 `search_memory`，并依据你在另一个 agent 里说过的话回答。

在这台机器上的一次真实运行（Hermes 历史）：

```
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 6456 new episodes
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 0 new episodes
```

## 为什么不只是另一个记忆服务器

大多数面向 agent 的记忆工具回答的是“我们聊过什么？”。Sephira 还会回答：*“谁被允许知道这些内容，我能否证明它被读取过？”*

- *每一轮都有范围* — 五个读取范围；授予的范围随令牌传递，越界请求会返回 `scope_denied` 并被记录。
- *可查看、可撤销的授权* — OAuth 2.1，支持动态客户端注册、PKCE S256 和通俗语言的授权页面，可在页面上取消勾选范围；撤销授权后，其访问令牌和刷新令牌会在下一次请求时失效。
- *回执* — 每次工具调用都会写入一条哈希链审计记录，被拒绝的调用也会记录。
- *负面上下文* — 边界（*“永远不要提……”*）与事实分开存放，永远不会被搜索到，并随每个上下文负载一起传递。
- *带来源的事实* — 修订记录、读取时校验的证据引用，以及需要你批准的 agent 提案。
- *本地优先* — 一个静态 Go 二进制文件、一个 SQLite 文件，无需 CGO，也不依赖云服务；托管服务只是同一二进制增加了账户功能。

## 它能做什么

- *捕获* — 读取 agent 已经写入的会话文件（JSONL、SQLite）。不抓取任何内容，也不会有任何数据离开本机。
- *记住* — 原始 episode 只追加；事实是派生的、带版本的，并链接到它们来源的 episode。agent 提出事实，只有你能接受。
- *服务* — 通过 stdio 提供 MCP 服务器，包含 `search_memory`、`get_context` 和 `remember`，每次调用都有审计记录。
- *控制* — `sephira review` 列出待处理的提案并接受或拒绝；`sephira audit -json` 显示每次读取。

## 目前可用的功能

| 部分 | 状态 |
| --- | --- |
| SQLite 存储、FTS5 搜索、迁移 | 可用 |
| MCP stdio 服务器：`search_memory` | 可用，已端到端测试 |
| `get_context`、`remember`（提案） | 可用，已测试 |
| 审计表、SHA-256 哈希链 | 可用；每次 search、get_context 和 remember 都写入一行 |
| `sephira capture`、`sephira audit`、`sephira review` | 可用 |
| Hermes 适配器 | 已在真实数据上验证：从 `state.db` 捕获 6,456 个 episode |
| Claude Code 适配器 | 已在来自 `claude-code-log` 语料的真实消息文件上验证 |
| Gemini CLI | 已在来自 Gemini CLI fork 的真实聊天文件上验证（模型命名的消息类型） |
| Codex、Cline、Roo Code、Cursor、Windsurf、OpenCode | 仅使用合成 fixture；真实文件验证待完成 |
| Antigravity（桌面应用 2.x / IDE / agy CLI） | 已在真实文件上验证（macOS，Antigravity IDE 2.8.0：28 份对话记录 → 1,063 个 episode）：读取 `~/.gemini/antigravity*`，工作区来自 `conversation_summaries.db`，轮次来自 `brain/<id>/.system_generated/logs/transcript_full.jsonl`（USER_INPUT → user，PLANNER_RESPONSE → assistant） |
| Scope 执行 | episode 带有 `scope`（`sephira capture -scope`；新 episode 默认 `work`，已有 episode 除非显式重新标记否则保留原范围）；MCP 服务器授予的范围来自 `SEPHIRA_SCOPES`（未设置时授予全部五个 + `propose`）；结果会被过滤，越界调用返回 `scope_denied`，拒绝记录为 `*_denied` |
| 密钥脱敏 | 始终开启：密钥、令牌、JWT、bearer 凭据和 URL 凭据、`password=` 形式的键值对在哈希、存储和 FTS 索引前都会变成 `[REDACTED:<kind>]`；在脱敏功能出现之前捕获的行会在首次打开时清理一次（保留 id，移除过期嵌入以便 `sephira index` 重建；包括事实/提案的声明和引用） |
| 混合搜索 | FTS5 BM25 与嵌入通过 RRF 融合；内置本地模型（`local/potion-base-8M`）是默认值，`SEPHIRA_EMBED_URL`/`SEPHIRA_EMBED_MODEL` 选择 HTTP 端点，`SEPHIRA_EMBED=off` 关闭向量（仅关键词） |
| 事实完整性 | 键控事实携带不可变的 `fact_revisions`；过期的 `expected_revision` 会以错误码 `conflict` 被拒绝；`evidence_quote` 在读取时校验，过期/无法验证的事实会从 `get_context` 中隐藏 |
| 提交关联 | `sephira link`（捕获后也会运行）会把 episode 前 2 分钟到后 20 分钟内的 git 提交关联起来；`get_episode` 会返回这些提交 |
| OAuth 2.1 + HTTP 传输 | `sephira serve` 提供 OAuth 2.1（动态客户端注册、PKCE S256 授权页面、15 分钟 EdDSA 访问令牌、30 天轮换刷新令牌、撤销），通过无状态 Streamable HTTP 提供 `POST /mcp`，并通过 bearer 令牌保护 `GET /bundle`；授权用 `sephira grants list` / `sephira grants revoke <id>` 管理 |
| OpenID Connect | 同一服务器也是最小 OpenID Provider：`/.well-known/openid-configuration`、`/jwks.json`（Ed25519，RFC 7638 `kid`）、`openid` 和 `profile` 范围、带 `nonce` 和可选 `name` 的 `id_token`、`/userinfo` |
| 负面上下文 | 所有者编写的规则，规定 agent 绝不能说什么，存放在自己的 `boundaries` 表中：永远不会建立 FTS 索引，永远不会作为事实或搜索结果返回，始终在 `get_context.boundaries` 和 `/bundle.boundaries` 中提供；通过 `sephira boundary add "<rule>" [-scope s]` / `list` / `remove <id>` 管理 |
| 托管多账户 | `sephira serve -hosted`：`/signup`、`/login`、`/logout` 和主页；argon2id 账户、哈希存储的 30 天会话（HttpOnly，SameSite=Lax）；`/oauth/authorize` 需要已登录会话，授权属于账户，令牌携带账户 id 作为 `sub`；每个账户的记忆位于 `<data-dir>/users/<id>/sephira.db`；`sephira sync` 将本地 episode、活跃事实和边界推送到 `POST /v1/import`（`sync` 范围） |

## 命令

```
sephira mcp
sephira serve [-db path] [-addr 127.0.0.1:7837] [-issuer URL] [-key path] [-name "Display Name"]
sephira serve -hosted [-data-dir dir] [-db control.db] [-addr addr] [-issuer URL]   # multi-account mode
sephira grants [-db path] [list | revoke <id>]
sephira boundary add "<rule>" [-scope identity|work|voice|preferences|projects] [-db path]
sephira boundary list [-db path]
sephira boundary remove <id> [-db path]
sephira account add <email> [-name "Display Name"] [-db path]   # bootstrap for hosted mode; password on stdin
sephira account list [-db path]
sephira sync -server https://memory.example [-token-file path] [-db local.db] [-batch 500]
sephira forget <episode-id|fact-id> [-db path]
sephira export -out bundle.json [-db path]
sephira import -in bundle.json [-db path]
sephira doctor [-json]
sephira capture [-source claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|antigravity|all]
               [-db path] [-checkpoint-dir dir] [-scope identity|work|voice|preferences|projects] [-dry-run]
sephira audit [-json] [-verify] [-db path]
sephira review [-db path] [accept <id> | reject <id>]
sephira search [-db path] [-limit n] [-json] [-scope s] [-since RFC3339] [-until RFC3339] <query>
sephira index [-db path] [-batch n]
sephira link [-db path] [-since RFC3339]
sephira version [-json]
sephira completion <bash|zsh|fish>
```

Shell 补全：把 `source <(sephira completion bash)` 加到 `~/.bashrc`，或在 `compinit` 之后把 `source <(sephira completion zsh)` 加到 `~/.zshrc`。使用 fish 时运行 `sephira completion fish > ~/.config/fish/completions/sephira.fish`。

默认值：数据库为 `~/.local/share/sephira/sephira.db`（或 `SEPHIRA_DB`），检查点位于 `<db path>.checkpoints/`（每个数据库一套；可以用 `-checkpoint-dir` 覆盖）。适配器路径可以通过 `SEPHIRA_CLAUDE_DIR`、`SEPHIRA_CODEX_DIR`、`SEPHIRA_GEMINI_DIR`、`SEPHIRA_CURSOR_DIR`、`SEPHIRA_WINDSURF_DIR`、`SEPHIRA_HERMES_DB`、`SEPHIRA_OPENCODE_DB`、`SEPHIRA_CLINE_DIR`、`SEPHIRA_ROO_DIR`、`SEPHIRA_ANTIGRAVITY_DIR` 覆盖（默认 `~/.gemini/antigravity`；另外两个入口 `antigravity-ide` 和 `antigravity-cli` 存在时也会扫描）。

混合搜索开箱即用：内置离线嵌入模型（`potion-base-8M`，Model2Vec，int8，MIT，会让二进制增加约 7.7 MB）无需网络和配置即可为文本生成嵌入；运行一次 `sephira index` 为已有 episode 生成嵌入。如果想改用 OpenAI 兼容端点（例如 Ollama 的 `http://localhost:11434/v1`），设置 `SEPHIRA_EMBED_URL` 和 `SEPHIRA_EMBED_MODEL`（以及可选的 `SEPHIRA_EMBED_API_KEY`）；设置 `SEPHIRA_EMBED=off` 则只使用关键词搜索。`sephira link` 会把 episode 所属项目目录中的 git 提交关联到 episode。

范围：`SEPHIRA_SCOPE` 设置默认捕获范围（也支持 `-scope`），`SEPHIRA_SCOPES` 限制 MCP 服务器通过 stdio 可以返回的内容（默认：全部五个读取范围加 `propose`）。通过 HTTP 访问时，授予的范围来自 bearer 令牌对应的授权，而不是 `SEPHIRA_SCOPES`。

`sephira serve` 默认只监听回环地址；`/healthz` 开放，`/mcp` 和 `/bundle` 需要 OAuth 访问令牌。Ed25519 签名密钥创建在 `<db dir>/oauth-signing.key`（权限 0600）。`sephira grants list` 显示每个授权的范围、标签和客户端；`sephira grants revoke <id>` 会在下一次请求时让该授权的访问令牌和刷新令牌失效。

托管模式（`sephira serve -hosted`）：同一服务器还提供 `/signup`、`/login`、`/logout`、主页和 `/audit`（已登录账户自己的审计日志，最近 200 行）。账户、会话和 OAuth 表位于 `-db` 控制数据库中；每个账户的记忆是 `<data-dir>/users/<account id>/sephira.db` 下的一个 SQLite 文件（默认数据目录：`<db dir>/hosted`）。`/oauth/authorize` 需要已登录会话（否则重定向到 `/login?next=…`），授权属于账户，令牌携带账户 id 作为 `sub`。会话是 HttpOnly、SameSite=Lax 的 cookie（issuer 为 https 时带 Secure），以 SHA-256 哈希保存，有效期 30 天；每个客户端每 15 分钟最多 10 次登录尝试。不经过页面的初始化方式：在控制数据库上运行 `sephira account add <email> -name "…"`。

在 Postgres 上运行托管模式（可选）：`sephira serve -hosted -store postgres`，配合 `SEPHIRA_PG_DSN`（应用角色的 DSN）和可选的 `SEPHIRA_PG_ADMIN_DSN`（启动时执行幂等 schema + RLS 迁移）。控制表（账户、会话、OAuth）共享；每个数据表都带有 `account_id`，并由 `FORCE ROW LEVEL SECURITY` 使用 `current_setting('sephira.account_id')` 的策略保护——每个账户的连接池在连接时固定这个设置，因此查询无法读取另一个账户的行。请以非超级用户角色（例如 `sephira_app`）连接应用；表由数据库所有者通过 `-pg-admin-dsn` 创建。SQLite 仍是默认值。

把本地数据库推送到托管账户：账户先以 `sync` 范围（以及它需要的任何读取范围）授权应用登录，`sephira sync -server <host>` 会把 episode、活跃事实、边界和删除墓碑分批发送到 `POST /v1/import`。令牌来自 `$SEPHIRA_TOKEN` 或 `-token-file`。导入按 id 幂等，所以重复运行 sync 只会添加新内容；每个请求写入一条 `sync` 审计记录。`sephira forget <episode-id|fact-id>` 会在本地删除一行（删除 episode 时也会带走它派生的事实、嵌入、链接和待处理提案），留下不含内容的墓碑和一条 `action: "forget"` 的审计记录（只包含范围和数量，不含内容、不含 id），下一次 sync 会在托管账户中移除相同的行。

当授权包含 `openid` 时，令牌端点还会返回 `id_token`（`sub`、`aud`、`nonce`；当授予 `profile` 且设置了 `-name` 时还包含 `name`）；`GET /userinfo` 返回同样的身份信息。边界是负面上下文：`sephira boundary add "Never mention my salary."` 保存一条规则，每个 `get_context` 和 `/bundle` 响应都会在 `boundaries` 中携带它，且不计入令牌预算。服务器保证规则会被送达，且永远不会被当作事实处理；但它无法强迫模型遵守规则。

`sephira export -out bundle.json` 会把所有 episode、活跃事实和未撤销的边界写入权限为 `0600` 的 JSON 文件（`{"version":1,"episodes":[...],"facts":[...],"boundaries":[...]}`），`sephira import -in bundle.json -db new.db` 会把它加载到另一个数据库，按 id 幂等（第二次导入不会添加任何内容）。`sephira doctor` 会打印每个捕获源到哪里查找历史、该路径是否存在以及包含多少个会话文件——捕获结果为 0 时先运行它；`-json` 以 JSON 返回同样的行（`name`、`path`、`exists`、`files`、`error?`）。`sephira audit -verify` 会遍历审计哈希链，报告 `audit chain ok, N rows` 或第一个损坏的 seq（退出码 1）。`sephira capture -dry-run` 会针对一个临时数据库解析并统计每个源的 episode，不写入任何内容，也不改动检查点。`sephira search` 支持 `-scope`（五个范围之一，或逗号分隔）和 `-since`/`-until`（RFC3339）。当一个源失败时，`sephira capture -source all` 会继续运行：失败的源打印错误行，其余源仍然会捕获。

## 文档

- [`docs/problem.md`](../../docs/problem.md) — 问题与非目标
- [`docs/design.md`](../../docs/design.md) — 数据模型、不变量、失败模式、ADR
- [`docs/architecture.md`](../../docs/architecture.md) — 组件、一次带范围的读取、审计链
- [`docs/protocol.md`](../../docs/protocol.md) — 工具、范围、令牌、错误
- [`docs/clients.md`](../../docs/clients.md) — 每个 MCP 客户端的复制粘贴配置
- [`docs/capture-matrix.md`](../../docs/capture-matrix.md) — 每个 agent 把历史存在哪里
- [`docs/roadmap.md`](../../docs/roadmap.md) — 已发布的版本和下一步
- [`AGENTS.md`](../../AGENTS.md) 和 [`CONTRIBUTING.md`](../../CONTRIBUTING.md) — 如何在这里工作

## 贡献

欢迎贡献；请先阅读 [`CONTRIBUTING.md`](../../CONTRIBUTING.md)。适合入手的任务带有 `good first issue` 标签——捕获适配器、客户端指南和小型 CLI 功能。问题、想法和“它坏了”的报告：请开 issue 或 Discussion。

想用编码 agent 参与贡献？把它指向 `AGENTS.md`、`docs/capture-matrix.md` 和你选中的 issue。里面有构建和测试命令、不变量以及适配器约定。

## 许可证

Apache-2.0。见 [`LICENSE`](../../LICENSE)。
