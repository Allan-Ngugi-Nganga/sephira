# sephira

[English](../../README.md) · [简体中文](README.zh-CN.md) · [日本語](README.ja.md) · **Español**

_Traducido del README en inglés; si hay diferencias, la versión en inglés manda._

[![Indexed on TensorBlock MCP Index](https://mcp-index.tensorblock.co/v1/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a/badge.svg)](https://www.tensorblock.co/mcp/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a)


[![CI](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml/badge.svg)](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](../../go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](../../LICENSE)
[![mcptry](https://mcptry.com/badge/io.github.Allan-Ngugi-Nganga/sephira)](https://mcptry.com/servers/io.github.Allan-Ngugi-Nganga/sephira)
[![Listed on mcpservers.org](https://mcpservers.org/badge.svg)](https://mcpservers.org/servers/allan-ngugi-nganga/sephira)
[![Sephira — listed on Serverdex](https://serverdex.io/brand/badge.svg)](https://serverdex.io/server/io-github-allan-ngugi-nganga-sephira?utm_source=badge)

**Memoria que te pertenece a ti, no a la aplicación de IA en la que estés.**

Cada agente de programación empieza sin conocerte. Vuelves a explicar tu stack, tus decisiones, el encargo que le diste esta mañana a otro agente, y lo que aprende cada uno se queda encerrado dentro de él. sephira captura las conversaciones que Claude Code, Cursor, Codex, Hermes y otros ya escriben en disco, las guarda en un único almacén local y entrega a cualquier cliente MCP una parte filtrada por ámbitos, con un registro de auditoría y una forma de revocarla.

Estado: **v0.18.1.** Captura, búsqueda, hechos, consentimiento (OAuth 2.1 + OIDC), contexto negativo, cuentas alojadas, sincronización y olvido funcionan de extremo a extremo.

**Web:** <https://ngugi.work/sephira/> · **Proveedor alojado:** <https://sephira.ngugi.work> Consulta [Lo que funciona hoy](#lo-que-funciona-hoy) para ver qué es real y qué sigue siendo solo de pruebas con fixtures.

## Demo

![Sephira en 32 segundos: captura el historial de Antigravity, un chat nuevo de Claude responde con search_memory y la lectura aparece en sephira audit](../../docs/demo.gif)

_32 segundos, sin sonido. `sephira capture -source antigravity` importa 1,077 episodios de las transcripciones de Google Antigravity; un chat nuevo de Claude llama a `search_memory` y responde a partir de ellos; `sephira audit` muestra la lectura registrada. ¿Prefieres vídeo? [`docs/demo.mp4`](../../docs/demo.mp4)._

## Funciona con

Cualquier cliente MCP sirve: Claude Code, Claude Desktop, Cursor, Codex CLI, Gemini CLI, Hermes, Cline, Roo Code, Windsurf, OpenCode, Zed.

La captura de historial está implementada para diez herramientas. Las comprobaciones con archivos reales existen para Antigravity (28 transcripciones → 1,063 episodios), Hermes (6,456 episodios), Claude Code (archivos de mensajes reales del corpus `claude-code-log`) y Gemini CLI (un archivo de chat real de un fork). Codex CLI, Cursor, Cline, Roo Code, Windsurf y OpenCode solo se han probado con fixtures: trátalos como experimentales hasta que la issue #28 los confirme con archivos reales. Claude Desktop y Zed son solo clientes MCP (sin captura).

## Pruébalo en un minuto

```sh
curl -fsSL https://raw.githubusercontent.com/Allan-Ngugi-Nganga/sephira/main/scripts/install.sh | sh
sephira capture -source all -db ./sephira.db   # import what is on this machine
```

El instalador coloca el último binario precompilado en `~/.local/bin` (Linux y macOS; `INSTALL_DIR=/some/dir` elige otro lugar) y limpia la marca de cuarentena de macOS. En Windows descarga `sephira-windows-amd64.exe` desde [Releases](https://github.com/Allan-Ngugi-Nganga/sephira/releases). Con un toolchain de Go: `go install github.com/Allan-Ngugi-Nganga/sephira/cmd/sephira@latest`. Desde un clon: `make build` (estático, sin CGO, → `bin/sephira`).

Conéctalo a cualquier cliente MCP: la configuración lista para copiar y pegar de cada uno está en [`docs/clients.md`](../../docs/clients.md). Claude Code (cambia `sephira` por `$PWD/bin/sephira` si lo compilaste desde un clon):

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -- sephira mcp
```

Esto concede los cinco ámbitos de lectura y `propose`. Para conectarlo con menos acceso, pasa solo lo que necesite el cliente, por ejemplo:

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -e SEPHIRA_SCOPES=work -- sephira mcp
```

Cursor (`mcp.json`):

```json
{"mcpServers": {"sephira": {"command": "/abs/path/bin/sephira", "args": ["mcp"],
                            "env": {"SEPHIRA_DB": "/abs/path/sephira.db"}}}}
```

Después, en un chat nuevo sin contexto previo, pregunta: *«¿en qué estoy trabajando?»*. El agente llama a `search_memory` y responde con lo que dijiste en otro agente.

Una ejecución real en esta máquina (historial de Hermes):

```
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 6456 new episodes
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 0 new episodes
```

## Por qué no es otro servidor de memoria

La mayoría de las herramientas de memoria para agentes responden a «¿de qué hablamos?». Sephira también responde a *«¿quién tiene permiso para saberlo y puedo demostrar qué se leyó?»*.

- *Ámbitos en cada turno*: cinco ámbitos de lectura; el conjunto concedido viaja con el token, y una petición fuera de ámbito devuelve `scope_denied` y queda registrada.
- *Consentimiento que puedes leer y revocar*: OAuth 2.1 con registro dinámico de clientes, PKCE S256 y una pantalla de consentimiento en lenguaje sencillo donde se pueden desmarcar ámbitos; revocar una concesión invalida sus tokens de acceso y de refresco en la siguiente petición.
- *Recibos*: cada llamada a una herramienta escribe una fila de auditoría encadenada por hash, incluidas las denegaciones.
- *Contexto negativo*: los límites (*«nunca menciones…»*) viven aparte de los hechos, nunca se pueden buscar y viajan con cada carga de contexto.
- *Hechos con procedencia*: revisiones, citas de evidencia comprobadas al leer y propuestas de agentes que necesitan tu aprobación.
- *Local primero*: un binario estático de Go, un archivo SQLite, sin CGO y sin dependencia de la nube; el proveedor alojado es el mismo binario con cuentas.

## Qué hace

- *Capturar*: lee los archivos de sesión que los agentes ya escriben (JSONL, SQLite). No se scrapea nada y nada sale de la máquina.
- *Recordar*: los episodios en bruto son de solo añadir; los hechos se derivan, se versionan y se enlazan al episodio del que salen. Los agentes proponen hechos; solo tú los aceptas.
- *Servir*: un servidor MCP por stdio con `search_memory`, `get_context` y `remember`, con una fila de auditoría por cada llamada.
- *Controlar*: `sephira review` lista las propuestas pendientes y las acepta o rechaza; `sephira audit -json` muestra todas las lecturas.

## Lo que funciona hoy

| Parte | Estado |
| --- | --- |
| Almacén SQLite, búsqueda FTS5, migraciones | funciona |
| Servidor MCP por stdio: `search_memory` | funciona, probado de extremo a extremo |
| `get_context`, `remember` (propuestas) | funciona, probado |
| Tabla de auditoría, cadena de hashes SHA-256 | funciona; cada search, get_context y remember escribe una fila |
| `sephira capture`, `sephira audit`, `sephira review` | funciona |
| Adaptador de Hermes | verificado con datos reales: 6,456 episodios desde `state.db` |
| Adaptador de Claude Code | verificado con archivos de mensajes reales del corpus `claude-code-log` |
| Gemini CLI | verificado con un archivo de chat real de un fork de Gemini CLI (tipos de mensaje con nombre de modelo) |
| Codex, Cline, Roo Code, Cursor, Windsurf, OpenCode | solo fixtures sintéticos; falta la verificación con archivos reales |
| Antigravity (app de escritorio 2.x / IDE / CLI agy) | verificado con archivos reales (macOS, Antigravity IDE 2.8.0: 28 transcripciones → 1,063 episodios): lee `~/.gemini/antigravity*`, el espacio de trabajo desde `conversation_summaries.db`, los turnos desde `brain/<id>/.system_generated/logs/transcript_full.jsonl` (USER_INPUT → user, PLANNER_RESPONSE → assistant) |
| Aplicación de ámbitos | los episodios llevan un `scope` (`sephira capture -scope`; los episodios nuevos usan `work` por defecto y los existentes conservan su ámbito salvo que se vuelvan a etiquetar explícitamente); los ámbitos concedidos al servidor MCP vienen de `SEPHIRA_SCOPES` (si no se define, concede los cinco + `propose`); los resultados se filtran, las llamadas fuera de ámbito fallan con `scope_denied` y las denegaciones se auditan como `*_denied` |
| Redacción de secretos | siempre activa: claves, tokens, JWT, credenciales bearer y de URL, y pares tipo `password=` se convierten en `[REDACTED:<kind>]` antes de hashear, guardar e indexar en FTS; las filas capturadas antes de que existiera la redacción se limpian una vez al abrir por primera vez (se conservan los ids, se eliminan las incrustaciones obsoletas para `sephira index`, incluidos los enunciados y citas de hechos y propuestas) |
| Búsqueda híbrida | FTS5 BM25 e incrustaciones fusionadas con RRF; el modelo local incluido (`local/potion-base-8M`) es el predeterminado; `SEPHIRA_EMBED_URL`/`SEPHIRA_EMBED_MODEL` seleccionan un endpoint HTTP; `SEPHIRA_EMBED=off` desactiva los vectores (solo palabras clave) |
| Integridad de hechos | los hechos con clave llevan `fact_revisions` inmutables; un `expected_revision` obsoleto se rechaza con el código de error `conflict`; `evidence_quote` se comprueba al leer y los hechos obsoletos o no verificables se ocultan de `get_context` |
| Vínculos con commits | `sephira link` (también se ejecuta tras la captura) enlaza commits de git desde 2 minutos antes hasta 20 minutos después de un episodio; `get_episode` los devuelve |
| OAuth 2.1 + transporte HTTP | `sephira serve` expone OAuth 2.1 (registro dinámico de clientes, pantalla de consentimiento con PKCE S256, tokens de acceso EdDSA de 15 minutos, tokens de refresco rotativos de 30 días, revocación), `POST /mcp` sobre Streamable HTTP sin estado y `GET /bundle` protegido por un token bearer; las concesiones se gestionan con `sephira grants list` / `sephira grants revoke <id>` |
| OpenID Connect | el mismo servidor es un OpenID Provider mínimo: `/.well-known/openid-configuration`, `/jwks.json` (Ed25519, `kid` RFC 7638), ámbitos `openid` y `profile`, `id_token` con `nonce` y `name` opcional, `/userinfo` |
| Contexto negativo | reglas escritas por el propietario sobre lo que los agentes nunca deben decir, en su propia tabla `boundaries`: nunca indexadas en FTS, nunca devueltas como hechos ni como resultados de búsqueda, siempre entregadas en `get_context.boundaries` y `/bundle.boundaries`; se gestionan con `sephira boundary add "<rule>" [-scope s]` / `list` / `remove <id>` |
| Multicuenta alojada | `sephira serve -hosted`: `/signup`, `/login`, `/logout` y una página de inicio; cuentas argon2id, sesiones de 30 días hasheadas (HttpOnly, SameSite=Lax); `/oauth/authorize` necesita una sesión, las concesiones pertenecen a la cuenta y los tokens llevan su id como `sub`; la memoria de cada cuenta es `<data-dir>/users/<id>/sephira.db`; `sephira sync` empuja episodios, hechos activos y límites locales a `POST /v1/import` (ámbito `sync`) |

## Comandos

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

Autocompletado de shell: añade `source <(sephira completion bash)` a `~/.bashrc`, o `source <(sephira completion zsh)` a `~/.zshrc` después de `compinit`. Para fish, ejecuta `sephira completion fish > ~/.config/fish/completions/sephira.fish`.

Valores por defecto: base de datos `~/.local/share/sephira/sephira.db` (o `SEPHIRA_DB`), checkpoints en `<db path>.checkpoints/` (un juego por base de datos; se puede sobrescribir con `-checkpoint-dir`). Las rutas de los adaptadores se pueden sobrescribir con `SEPHIRA_CLAUDE_DIR`, `SEPHIRA_CODEX_DIR`, `SEPHIRA_GEMINI_DIR`, `SEPHIRA_CURSOR_DIR`, `SEPHIRA_WINDSURF_DIR`, `SEPHIRA_HERMES_DB`, `SEPHIRA_OPENCODE_DB`, `SEPHIRA_CLINE_DIR`, `SEPHIRA_ROO_DIR`, `SEPHIRA_ANTIGRAVITY_DIR` (por defecto `~/.gemini/antigravity`; las otras superficies `antigravity-ide` y `antigravity-cli` se escanean si existen).

La búsqueda híbrida funciona sin configuración: un modelo de incrustaciones offline incluido (`potion-base-8M`, Model2Vec, int8, MIT; añade unos 7.7 MB al binario) incrusta texto sin red ni configuración; ejecuta `sephira index` una vez para incrustar los episodios existentes. Para usar en su lugar un endpoint compatible con OpenAI (por ejemplo Ollama en `http://localhost:11434/v1`), define `SEPHIRA_EMBED_URL` y `SEPHIRA_EMBED_MODEL` (y opcionalmente `SEPHIRA_EMBED_API_KEY`); define `SEPHIRA_EMBED=off` para búsqueda solo por palabras clave. `sephira link` asocia commits de git a episodios desde el directorio del proyecto del episodio.

Ámbitos: `SEPHIRA_SCOPE` define el ámbito de captura predeterminado (también `-scope`), y `SEPHIRA_SCOPES` restringe lo que el servidor MCP puede devolver por stdio (por defecto: los cinco ámbitos de lectura más `propose`). Por HTTP, los ámbitos concedidos vienen de la concesión del token bearer, no de `SEPHIRA_SCOPES`.

`sephira serve` escucha en loopback por defecto; `/healthz` es abierto, `/mcp` y `/bundle` necesitan un token de acceso OAuth. La clave de firma Ed25519 se crea en `<db dir>/oauth-signing.key` (0600). `sephira grants list` muestra cada concesión con sus ámbitos, etiqueta y cliente; `sephira grants revoke <id>` invalida sus tokens de acceso y de refresco en la siguiente petición.

Modo alojado (`sephira serve -hosted`): el mismo servidor sirve también `/signup`, `/login`, `/logout`, una página de inicio y `/audit` (el registro de auditoría de la cuenta que ha iniciado sesión, últimas 200 filas). Las cuentas, sesiones y tablas OAuth viven en la base de datos de control `-db`; la memoria de cada cuenta es un archivo SQLite bajo `<data-dir>/users/<account id>/sephira.db` (directorio de datos por defecto: `<db dir>/hosted`). `/oauth/authorize` necesita una sesión iniciada (si no, redirige a `/login?next=…`), las concesiones pertenecen a la cuenta y los tokens llevan el id de la cuenta como `sub`. Las sesiones son cookies HttpOnly y SameSite=Lax (Secure si el issuer es https), guardadas como hashes SHA-256, de 30 días; los intentos de inicio de sesión se limitan a 10 por cada 15 minutos y cliente. Para arrancar sin las páginas: `sephira account add <email> -name "…"` sobre la base de datos de control.

Modo alojado sobre Postgres (opcional): `sephira serve -hosted -store postgres` con `SEPHIRA_PG_DSN` (el DSN del rol de aplicación) y opcionalmente `SEPHIRA_PG_ADMIN_DSN` (ejecuta la migración idempotente de esquema + RLS al arrancar). Las tablas de control (cuentas, sesiones, OAuth) se comparten; todas las tablas de datos llevan `account_id` y están protegidas por `FORCE ROW LEVEL SECURITY` con una política sobre `current_setting('sephira.account_id')`: el pool de cada cuenta fija ese ajuste al conectar, así que una consulta no puede leer las filas de otra cuenta. Conecta la app con un rol que no sea superusuario (por ejemplo `sephira_app`); las tablas las crea el propietario de la base de datos mediante `-pg-admin-dsn`. SQLite sigue siendo el valor por defecto.

Enviar una base de datos local a una cuenta alojada: la cuenta autoriza a una app con el ámbito `sync` (más los ámbitos de lectura que quiera), y `sephira sync -server <host>` envía episodios, hechos activos, límites y lápidas de borrado por lotes a `POST /v1/import`. El token viene de `$SEPHIRA_TOKEN` o de `-token-file`. La importación es idempotente por id, así que volver a ejecutar sync solo añade lo nuevo; se escribe una fila de auditoría `sync` por petición. `sephira forget <episode-id|fact-id>` elimina una fila en local (un episodio se lleva sus hechos derivados, incrustaciones, vínculos y propuestas pendientes), deja una lápida sin contenido y una fila de auditoría con `action: "forget"` (solo ámbito y recuento, sin contenido ni ids), y el siguiente sync elimina las mismas filas en la cuenta alojada.

Si la concesión incluye `openid`, el endpoint de token también devuelve un `id_token` (`sub`, `aud`, `nonce`; `name` cuando se concede `profile` y se definió `-name`); `GET /userinfo` devuelve la misma identidad. Los límites son contexto negativo: `sephira boundary add "Never mention my salary."` guarda una regla que cada respuesta de `get_context` y `/bundle` lleva en `boundaries`, fuera del presupuesto de tokens. El servidor garantiza que la regla se entrega y que nunca se trata como un hecho; no puede obligar a un modelo a obedecerla.

`sephira export -out bundle.json` escribe todos los episodios, hechos activos y límites no revocados en un archivo JSON con permisos `0600` (`{"version":1,"episodes":[...],"facts":[...],"boundaries":[...]}`), y `sephira import -in bundle.json -db new.db` lo carga en otra base de datos, de forma idempotente por id (una segunda importación no añade nada). `sephira doctor` imprime dónde busca cada fuente de captura el historial, si esa ruta existe y cuántos archivos de sesión contiene; ejecútalo primero cuando una captura dé cero. `-json` devuelve las mismas filas como JSON (`name`, `path`, `exists`, `files`, `error?`). `sephira audit -verify` recorre la cadena de hashes de auditoría e informa `audit chain ok, N rows` o el primer seq roto (código de salida 1). `sephira capture -dry-run` analiza y cuenta episodios de cada fuente contra una base de datos temporal, sin escribir nada y sin tocar los checkpoints. `sephira search` acepta `-scope` (uno de los cinco, o separados por comas) y `-since`/`-until` (RFC3339). `sephira capture -source all` continúa cuando falla una fuente: la fuente que falla imprime una línea de error y el resto sigue capturando.

## Documentación

- [`docs/problem.md`](../../docs/problem.md) — el problema y los no-objetivos
- [`docs/design.md`](../../docs/design.md) — modelo de datos, invariantes, modos de fallo, ADR
- [`docs/architecture.md`](../../docs/architecture.md) — componentes, una lectura con ámbito de extremo a extremo, la cadena de auditoría
- [`docs/protocol.md`](../../docs/protocol.md) — herramientas, ámbitos, tokens, errores
- [`docs/clients.md`](../../docs/clients.md) — configuración lista para copiar y pegar de cada cliente MCP
- [`docs/capture-matrix.md`](../../docs/capture-matrix.md) — dónde guarda el historial cada agente
- [`docs/roadmap.md`](../../docs/roadmap.md) — versiones publicadas y lo que viene después
- [`AGENTS.md`](../../AGENTS.md) y [`CONTRIBUTING.md`](../../CONTRIBUTING.md) — cómo trabajar aquí

## Contribuir

Las contribuciones son bienvenidas; lee primero [`CONTRIBUTING.md`](../../CONTRIBUTING.md). Los buenos puntos de partida están etiquetados `good first issue`: adaptadores de captura, guías de clientes y pequeñas funciones de CLI. Preguntas, ideas y avisos de «se rompió»: abre una issue o una Discussion.

¿Contribuyes con un agente de programación? Apúntalo a `AGENTS.md`, `docs/capture-matrix.md` y la issue que elegiste. Ahí están los comandos de build y test, los invariantes y el contrato de adaptadores.

## Licencia

Apache-2.0. Consulta [`LICENSE`](../../LICENSE).
