# sephira

[English](../../README.md) · [简体中文](README.zh-CN.md) · **日本語** · [Español](README.es.md)

_英語版 README からの翻訳です。内容に差異がある場合は英語版が優先されます。_

[![Indexed on TensorBlock MCP Index](https://mcp-index.tensorblock.co/v1/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a/badge.svg)](https://www.tensorblock.co/mcp/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a)


[![CI](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml/badge.svg)](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](../../go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](../../LICENSE)
[![mcptry](https://mcptry.com/badge/io.github.Allan-Ngugi-Nganga/sephira)](https://mcptry.com/servers/io.github.Allan-Ngugi-Nganga/sephira)
[![Listed on mcpservers.org](https://mcpservers.org/badge.svg)](https://mcpservers.org/servers/allan-ngugi-nganga/sephira)
[![Sephira — listed on Serverdex](https://serverdex.io/brand/badge.svg)](https://serverdex.io/server/io-github-allan-ngugi-nganga-sephira?utm_source=badge)

**使っている AI アプリにではなく、あなた自身に属するメモリ。**

コーディングエージェントは、最初はあなたのことを何も知りません。あなたは技術スタック、過去の決定、今朝別のエージェントに渡した依頼を何度も説明し直すことになり、それぞれのエージェントが学んだことはその中に閉じ込められたままになります。sephira は、Claude Code、Cursor、Codex、Hermes などがすでにディスクへ書き出している会話を取得し、ひとつのローカルストアに保存します。そして、任意の MCP クライアントにスコープで絞り込んだ内容を渡します。監査ログと取り消しの手段も一緒に提供します。

ステータス：**v0.18.1。** 取得、検索、ファクト、同意（OAuth 2.1 + OIDC）、ネガティブコンテキスト、ホスト型アカウント、同期、削除はすべてエンドツーエンドで動作します。

**ウェブサイト：** <https://ngugi.work/sephira/> · **ホスト型プロバイダー：** <https://sephira.ngugi.work> 実際に動いているものと、まだフィクスチャだけでテストしているものは、[現在できること](#現在できること) を参照してください。

## デモ

![Sephira の 32 秒デモ：Antigravity の履歴を取り込み、新しい Claude チャットが search_memory で答える。その読み取りは sephira audit に記録される](../../docs/demo.gif)

_32 秒、無音。`sephira capture -source antigravity` が Google Antigravity の会話ログから 1,077 個のエピソードを取り込み、新しい Claude チャットが `search_memory` を呼んで答えます。`sephira audit` にはその読み取りが残ります。動画なら [`docs/demo.mp4`](../../docs/demo.mp4)。_

## 対応クライアント

任意の MCP クライアントで使えます：Claude Code、Claude Desktop、Cursor、Codex CLI、Gemini CLI、Hermes、Cline、Roo Code、Windsurf、OpenCode、Zed。

履歴の取得は 10 種類のツール向けに実装されています。実ファイルでの確認は Antigravity（28 件の会話ログ → 1,063 エピソード）、Hermes（6,456 エピソード）、Claude Code（`claude-code-log` コーパスの実メッセージファイル）、Gemini CLI（あるフォークの実チャットファイル 1 件）で行っています。Codex CLI、Cursor、Cline、Roo Code、Windsurf、OpenCode はフィクスチャでのテストのみです。issue #28 で実ファイルでの確認が終わるまでは実験的機能として扱ってください。Claude Desktop と Zed は MCP クライアント専用で、履歴は取得しません。

## 1 分で試す

```sh
curl -fsSL https://raw.githubusercontent.com/Allan-Ngugi-Nganga/sephira/main/scripts/install.sh | sh
sephira capture -source all -db ./sephira.db   # import what is on this machine
```

インストーラーは最新のビルド済みバイナリを `~/.local/bin` に置き（Linux と macOS 対応、`INSTALL_DIR=/some/dir` で別の場所を指定可能）、macOS の隔離フラグを解除します。Windows では [Releases](https://github.com/Allan-Ngugi-Nganga/sephira/releases) から `sephira-windows-amd64.exe` をダウンロードしてください。Go ツールチェーンがある場合は `go install github.com/Allan-Ngugi-Nganga/sephira/cmd/sephira@latest`。クローンからビルドする場合は `make build`（静的ビルド、CGO 不要、`bin/sephira` に出力）。

任意の MCP クライアントに接続します。クライアントごとのコピペ用設定は [`docs/clients.md`](../../docs/clients.md) にあります。Claude Code の場合（クローンからビルドしたなら `sephira` を `$PWD/bin/sephira` に置き換えてください）：

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -- sephira mcp
```

これで 5 つの読み取りスコープと `propose` がすべて許可されます。権限を絞りたい場合は、クライアントに必要なものだけを渡します。例：

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -e SEPHIRA_SCOPES=work -- sephira mcp
```

Cursor（`mcp.json`）：

```json
{"mcpServers": {"sephira": {"command": "/abs/path/bin/sephira", "args": ["mcp"],
                            "env": {"SEPHIRA_DB": "/abs/path/sephira.db"}}}}
```

その後、事前のコンテキストがない新しいチャットで *「私は今何をしている？」* と聞いてください。エージェントは `search_memory` を呼び、別のエージェントで話した内容をもとに答えます。

このマシンでの実際の実行例（Hermes の履歴）：

```
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 6456 new episodes
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 0 new episodes
```

## なぜ、ただのメモリサーバーではないのか

エージェント向けのメモリツールの多くは「何を話したか」に答えます。Sephira はさらに *「誰がそれを知ることを許可されているのか、読み取られたことを証明できるのか」* にも答えます。

- *すべてのターンにスコープ* — 5 つの読み取りスコープがあり、許可された範囲はトークンと一緒に運ばれます。範囲外のリクエストは `scope_denied` を返し、記録されます。
- *読んで取り消せる同意* — OAuth 2.1 の動的クライアント登録、PKCE S256、スコープを外せる平易な言葉の同意画面。許可を取り消すと、そのアクセストークンとリフレッシュトークンは次のリクエストで無効になります。
- *記録* — ツール呼び出しは拒否されたものも含め、すべてハッシュチェーン付きの監査行を書き込みます。
- *ネガティブコンテキスト* — 境界（*「絶対に話さないで…」*）はファクトとは別に保存され、検索対象にならず、すべてのコンテキストに一緒に渡されます。
- *出典付きのファクト* — リビジョン、読み取り時に検証される証拠の引用、そしてあなたの承認が必要なエージェントからの提案。
- *ローカルファースト* — 静的 Go バイナリ 1 つ、SQLite ファイル 1 つ。CGO なし、クラウド依存なし。ホスト型プロバイダーは同じバイナリにアカウント機能を加えたものです。

## できること

- *取得* — エージェントがすでに書き出しているセッションファイル（JSONL、SQLite）を読みます。スクレイピングは行わず、データがマシンの外に出ることもありません。
- *記憶* — 生のエピソードは追記専用です。ファクトは派生・バージョン管理され、元のエピソードにリンクされます。ファクトを提案できるのはエージェントで、受け入れるのはあなただけです。
- *提供* — stdio 経由の MCP サーバー。`search_memory`、`get_context`、`remember` を備え、すべての呼び出しに監査行が付きます。
- *管理* — `sephira review` は保留中の提案を一覧表示し、承認または却下します。`sephira audit -json` はすべての読み取りを表示します。

## 現在できること

| 部分 | 状態 |
| --- | --- |
| SQLite ストア、FTS5 検索、マイグレーション | 動作中 |
| MCP stdio サーバー：`search_memory` | 動作中、エンドツーエンドでテスト済み |
| `get_context`、`remember`（提案） | 動作中、テスト済み |
| 監査テーブル、SHA-256 ハッシュチェーン | 動作中。search、get_context、remember のたびに 1 行書き込む |
| `sephira capture`、`sephira audit`、`sephira review` | 動作中 |
| Hermes アダプター | 実データで確認済み：`state.db` から 6,456 エピソード |
| Claude Code アダプター | `claude-code-log` コーパスの実メッセージファイルで確認済み |
| Gemini CLI | Gemini CLI フォークの実チャットファイルで確認済み（モデル名付きのメッセージ種別） |
| Codex、Cline、Roo Code、Cursor、Windsurf、OpenCode | 合成フィクスチャのみ。実ファイルでの確認は未完了 |
| Antigravity（デスクトップアプリ 2.x / IDE / agy CLI） | 実ファイルで確認済み（macOS、Antigravity IDE 2.8.0：28 件の会話ログ → 1,063 エピソード）：`~/.gemini/antigravity*` を読み、ワークスペースは `conversation_summaries.db`、ターンは `brain/<id>/.system_generated/logs/transcript_full.jsonl` から取得（USER_INPUT → user、PLANNER_RESPONSE → assistant） |
| スコープの強制 | エピソードは `scope` を持ちます（`sephira capture -scope`）。新しいエピソードは既定で `work`、既存のものは明示的に付け直さない限り元のスコープを保持します。MCP サーバーに許可されたスコープは `SEPHIRA_SCOPES` から決まり（未設定なら 5 つすべて + `propose`）、結果はフィルタされ、範囲外の呼び出しは `scope_denied` で失敗し、拒否は `*_denied` として監査されます |
| シークレットのマスク | 常に有効：キー、トークン、JWT、bearer 認証情報と URL の認証情報、`password=` 形式の組は、ハッシュ化・保存・FTS インデックス化の前に `[REDACTED:<kind>]` になります。マスク機能以前に取り込まれた行は、初回オープン時に一度だけクリーンアップされます（id は保持し、古い埋め込みは `sephira index` のために削除。ファクトや提案の主張と引用も対象） |
| ハイブリッド検索 | FTS5 BM25 と埋め込みを RRF で統合。同梱のローカルモデル（`local/potion-base-8M`）が既定で、`SEPHIRA_EMBED_URL`/`SEPHIRA_EMBED_MODEL` で HTTP エンドポイントを選び、`SEPHIRA_EMBED=off` でベクトルを無効化（キーワードのみ） |
| ファクトの整合性 | キー付きファクトは不変の `fact_revisions` を持ちます。古い `expected_revision` はエラーコード `conflict` で拒否されます。`evidence_quote` は読み取り時に検証され、古い・検証できないファクトは `get_context` から隠されます |
| コミットの関連付け | `sephira link`（取得後にも実行）は、エピソードの 2 分前から 20 分後までの git コミットを関連付けます。`get_episode` がそれらを返します |
| OAuth 2.1 + HTTP トランスポート | `sephira serve` は OAuth 2.1（動的クライアント登録、PKCE S256 同意画面、15 分の EdDSA アクセストークン、30 日のローテーションするリフレッシュトークン、取り消し）を提供し、ステートレスな Streamable HTTP で `POST /mcp`、bearer トークンで保護された `GET /bundle` を公開します。許可は `sephira grants list` / `sephira grants revoke <id>` で管理します |
| OpenID Connect | 同じサーバーが最小限の OpenID Provider にもなります：`/.well-known/openid-configuration`、`/jwks.json`（Ed25519、RFC 7638 `kid`）、`openid` と `profile` スコープ、`nonce` と任意の `name` を含む `id_token`、`/userinfo` |
| ネガティブコンテキスト | 所有者が書いた、エージェントが絶対に言ってはいけないルールを専用の `boundaries` テーブルに保存します。FTS インデックスには決して入れず、ファクトや検索結果としても返さず、常に `get_context.boundaries` と `/bundle.boundaries` で渡します。`sephira boundary add "<rule>" [-scope s]` / `list` / `remove <id>` で管理します |
| ホスト型マルチアカウント | `sephira serve -hosted`：`/signup`、`/login`、`/logout` とホームページ。argon2id のアカウント、ハッシュ化した 30 日セッション（HttpOnly、SameSite=Lax）。`/oauth/authorize` にはログイン済みセッションが必要で、許可はアカウントに属し、トークンはアカウント id を `sub` として運びます。各アカウントのメモリは `<data-dir>/users/<id>/sephira.db`。`sephira sync` はローカルのエピソード、有効なファクト、境界を `POST /v1/import`（`sync` スコープ）へ送ります |

## コマンド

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

シェル補完：`source <(sephira completion bash)` を `~/.bashrc` に、または `compinit` の後に `source <(sephira completion zsh)` を `~/.zshrc` に追加してください。fish では `sephira completion fish > ~/.config/fish/completions/sephira.fish` を実行します。

既定値：データベースは `~/.local/share/sephira/sephira.db`（または `SEPHIRA_DB`）、チェックポイントは `<db path>.checkpoints/`（データベースごとに 1 組、`-checkpoint-dir` で上書き可能）。アダプターのパスは `SEPHIRA_CLAUDE_DIR`、`SEPHIRA_CODEX_DIR`、`SEPHIRA_GEMINI_DIR`、`SEPHIRA_CURSOR_DIR`、`SEPHIRA_WINDSURF_DIR`、`SEPHIRA_HERMES_DB`、`SEPHIRA_OPENCODE_DB`、`SEPHIRA_CLINE_DIR`、`SEPHIRA_ROO_DIR`、`SEPHIRA_ANTIGRAVITY_DIR` で上書きできます（既定は `~/.gemini/antigravity`。他のサーフェス `antigravity-ide` と `antigravity-cli` があれば併せてスキャンします）。

ハイブリッド検索はすぐに使えます。同梱のオフライン埋め込みモデル（`potion-base-8M`、Model2Vec、int8、MIT。バイナリが約 7.7 MB 増えます）がネットワークも設定もなしにテキストを埋め込みます。既存のエピソードを埋め込むには `sephira index` を一度実行してください。代わりに OpenAI 互換のエンドポイント（例：Ollama の `http://localhost:11434/v1`）を使う場合は、`SEPHIRA_EMBED_URL` と `SEPHIRA_EMBED_MODEL`（必要なら `SEPHIRA_EMBED_API_KEY` も）を設定します。`SEPHIRA_EMBED=off` にするとキーワード検索のみになります。`sephira link` はエピソードのプロジェクトディレクトリにある git コミットを関連付けます。

スコープ：`SEPHIRA_SCOPE` は既定の取得スコープを設定します（`-scope` も可）。`SEPHIRA_SCOPES` は MCP サーバーが stdio で返してよい範囲を制限します（既定：5 つの読み取りスコープすべて + `propose`）。HTTP では、許可されたスコープは `SEPHIRA_SCOPES` ではなく bearer トークンの許可から来ます。

`sephira serve` は既定でループバックのみを待ち受けます。`/healthz` は公開され、`/mcp` と `/bundle` には OAuth アクセストークンが必要です。Ed25519 署名キーは `<db dir>/oauth-signing.key`（0600）に作成されます。`sephira grants list` は各許可のスコープ、ラベル、クライアントを表示します。`sephira grants revoke <id>` は次のリクエストでそのアクセストークンとリフレッシュトークンを無効にします。

ホストモード（`sephira serve -hosted`）：同じサーバーが `/signup`、`/login`、`/logout`、ホームページ、`/audit`（ログイン中のアカウント自身の監査ログ、最新 200 行）も提供します。アカウント、セッション、OAuth の各テーブルは `-db` の制御データベースにあります。各アカウントのメモリは `<data-dir>/users/<account id>/sephira.db` の SQLite ファイルです（既定のデータディレクトリ：`<db dir>/hosted`）。`/oauth/authorize` にはログイン済みセッションが必要です（なければ `/login?next=…` にリダイレクト）。許可はアカウントに属し、トークンはアカウント id を `sub` として運びます。セッションは HttpOnly、SameSite=Lax の cookie（issuer が https なら Secure）で、SHA-256 ハッシュとして 30 日保存されます。ログイン試行はクライアントごとに 15 分あたり 10 回までです。ページを使わずに初期化するには、制御データベースで `sephira account add <email> -name "…"` を実行します。

Postgres 上のホストモード（任意）：`sephira serve -hosted -store postgres` に `SEPHIRA_PG_DSN`（アプリケーションロールの DSN）を渡し、必要なら `SEPHIRA_PG_ADMIN_DSN`（起動時に冪等なスキーマ + RLS マイグレーションを実行）も渡します。制御テーブル（accounts、sessions、OAuth）は共有されます。すべてのデータテーブルは `account_id` を持ち、`FORCE ROW LEVEL SECURITY` と `current_setting('sephira.account_id')` を使うポリシーで守られます。各アカウントのプールが接続時にこの設定を固定するため、あるクエリが別のアカウントの行を読むことはできません。アプリは非スーパーユーザーロール（例：`sephira_app`）で接続してください。テーブルはデータベース所有者が `-pg-admin-dsn` で作成します。SQLite が引き続き既定です。

ローカルデータベースをホスト型アカウントに送る：アカウントはアプリを `sync` スコープ（必要なら読み取りスコープも）で認可し、`sephira sync -server <host>` がエピソード、有効なファクト、境界、削除のトゥームストーンをバッチで `POST /v1/import` に送ります。トークンは `$SEPHIRA_TOKEN` または `-token-file` から取得します。インポートは id により冪等なので、sync を再実行しても新しいものだけが追加されます。リクエストごとに `sync` の監査行が 1 行書き込まれます。`sephira forget <episode-id|fact-id>` はローカルで行を削除し（エピソードの場合は派生ファクト、埋め込み、リンク、保留中の提案も一緒に削除）、内容を持たないトゥームストーンと `action: "forget"` の監査行（スコープと件数のみで、内容も id も含まない）を残します。次の sync でホスト型アカウントからも同じ行が削除されます。

許可に `openid` が含まれる場合、トークンエンドポイントは `id_token` も返します（`sub`、`aud`、`nonce`。`profile` が許可され `-name` が設定されていれば `name` も含む）。`GET /userinfo` は同じ identity を返します。境界はネガティブコンテキストです：`sephira boundary add "Never mention my salary."` は、すべての `get_context` と `/bundle` レスポンスが `boundaries` に含めるルールを保存します。トークン予算の外です。サーバーはルールが必ず届き、ファクトとして扱われないことを保証しますが、モデルに従わせることはできません。

`sephira export -out bundle.json` は、すべてのエピソード、有効なファクト、取り消されていない境界を `0600` の JSON ファイル（`{"version":1,"episodes":[...],"facts":[...],"boundaries":[...]}`）に書き出します。`sephira import -in bundle.json -db new.db` は別のデータベースに読み込み、id により冪等です（2 回目のインポートでは何も追加されません）。`sephira doctor` は各取得ソースが履歴をどこで探すか、そのパスが存在するか、セッションファイルがいくつあるかを表示します。取得結果が 0 件のときはまずこれを実行してください。`-json` は同じ行を JSON で返します（`name`、`path`、`exists`、`files`、`error?`）。`sephira audit -verify` は監査ハッシュチェーンをたどり、`audit chain ok, N rows` または最初に壊れた seq を報告します（終了コード 1）。`sephira capture -dry-run` は使い捨てのデータベースに対して各ソースのエピソードを解析・件数表示し、何も書き込まず、チェックポイントも変更しません。`sephira search` は `-scope`（5 つのうち 1 つ、またはカンマ区切り）と `-since`/`-until`（RFC3339）を受け付けます。`sephira capture -source all` は 1 つのソースが失敗しても続行します。失敗したソースはエラー行を表示し、残りのソースは取得を続けます。

## ドキュメント

- [`docs/problem.md`](../../docs/problem.md) — 課題と非ゴール
- [`docs/design.md`](../../docs/design.md) — データモデル、不変条件、失敗モード、ADR
- [`docs/architecture.md`](../../docs/architecture.md) — コンポーネント、スコープ付き読み取りの流れ、監査チェーン
- [`docs/protocol.md`](../../docs/protocol.md) — ツール、スコープ、トークン、エラー
- [`docs/clients.md`](../../docs/clients.md) — 各 MCP クライアントのコピペ用設定
- [`docs/capture-matrix.md`](../../docs/capture-matrix.md) — 各エージェントが履歴を保存する場所
- [`docs/roadmap.md`](../../docs/roadmap.md) — リリース済みバージョンと次の予定
- [`AGENTS.md`](../../AGENTS.md) と [`CONTRIBUTING.md`](../../CONTRIBUTING.md) — このリポジトリでの作業方法

## コントリビュート

コントリビューションは歓迎します。まず [`CONTRIBUTING.md`](../../CONTRIBUTING.md) を読んでください。`good first issue` ラベルの付いたタスクは入り口としておすすめです：取得アダプター、クライアントガイド、小さな CLI 機能など。質問、アイデア、「壊れた」という報告は issue または Discussion でどうぞ。

コーディングエージェントと一緒にコントリビュートする場合は、`AGENTS.md`、`docs/capture-matrix.md`、選んだ issue をエージェントに渡してください。ビルドとテストのコマンド、不変条件、アダプターの契約が書かれています。

## ライセンス

Apache-2.0。[`LICENSE`](../../LICENSE) を参照してください。
