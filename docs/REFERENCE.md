# Reference

Everything the README used to explain in one long page. The README is the pitch; this
file is the manual.

## Every command

```bash
weave                      # status, and what to do next
weave demo [dir] [--live]  # a sample shop in a temp folder (or dir): map, a renamed endpoint, the gate fails with the route it meant, the fix passes; --live opens the live map and waits for Enter between steps
weave explore              # the map as one file you can open
weave serve [--port 7777]  # the map hosted, with actions (loopback only), opened in your browser (--no-open skips it); a busy default port moves to the next free one
weave live                 # the same server opened on /live: screens → endpoints → tables, lit up by the uncommitted change as files change; broken calls red, fixed ones green
                            # the project dropdown lists every repo weave has indexed; /p/<name>/ is its panel
weave wiki                 # a page per module, endpoint, screen, table, change
weave wiki --out docs/wiki # a wiki you can commit
weave wiki --check         # exit 1 when the pages describe an older tree
weave context <file...>    # --budget 250; --depth code for a window at each anchor
weave impact  <file...>    # the full blast radius
weave plan    <change> [T3]
weave change  [slug]
weave spec new <name> [--title …]   # a change record under specs/changes/ (proposal, tasks, spec delta)
weave spec list [--json]   # every change with its tasks; --json adds capabilities and views
weave spec show <specs/…md> [--json]  # one spec file; --json adds the rendered HTML
weave spec save <specs/…md> < text   # write a spec file from stdin
weave spec task done|reopen <change> <T1>
weave spec rm <change>
weave search  <query>
weave grep    <text>       # --regex, --limit; graph files rank first
weave check   [file...]    # no args = git diff; exit 1 broken contract, exit 2 could not run
weave hook                 # for an agent hook: exit 2 contract, exit 1 gate could not run
weave fires   [--since N]  # what the hook has seen: runs, failures, average time
weave delta   [ref]        # what the graph gained or lost
weave remember --note "…" <file...>
weave recall  [file...]
weave memory               # all notes (--prune drops ownership notes and repeats, --clear drops all)
weave learn   [list]       # the team's learnings (--drafts, --json); see "Team learnings"
weave learn   add "…" --about <target> [--why …] [--kind …] [--forbid-call "GET /x" [--from glob]] [--forbid-text re [--in glob]] [--warn]
weave learn   for <file...>  # the learnings a change to these files reaches
weave learn   show|accept|rm <name>   # accept --all accepts every draft
weave learn   seed [--commits N] [--prs N] [--repo owner/name] [--max N]
weave gain    [--since N]  # tokens served over the last N days
weave evidence [REQ...]    # which requirements a JUnit report proves
weave doctor               # graph health and what it could not read
weave perf    [--runs N]   # index timings over time
weave projects             # every registered repo
weave init    [--upgrade] [--hooks] [--no-instructions] [--only claude,cursor,vscode,opencode]
weave forget  <name>
weave mcp     [--all] [--all-tools]   # MCP on stdio; --all: every project, --all-tools: every tool
weave --version

--root <dir>        point at a specific checkout
--project <name>    use a registered project from anywhere
--budget <tokens>   context size (default 350)
--depth code        context: a short window at each anchor (never whole files)
--out <file|dir>    output path for explore and wiki
--since <ref>       explore: what changed since this git ref
```

## Several projects

Every command registers the repo it ran in, so the list builds itself:

```bash
weave projects
```

```
name           size                                path
shop           745 files · 196 ep ·  87 changes    ~/code/shop
weave           25 files ·   5 ep ·  1 changes    ~/code/weave
```

Then work on any of them from anywhere — no `cd`, no paths:

```bash
weave --project shopfront plan 2026-10-19-ui-restyle
weave --project weave explore
```

Names match loosely (`shopfront`, `Shop-Front` and `shop-front` are the same), a unique fragment is
enough (`print`), and an ambiguous one is refused with the candidates listed.
`weave forget <name>` drops one.

One MCP entry for all of them:

```bash
claude mcp add weave -- /abs/path/weave mcp --all
```

Every tool then takes an optional `project` argument. Without `--all` the schema stays lean
and the server answers for the repo it was started in.

## Connecting an agent

`weave init` writes MCP configs for every client it can, without touching files that exist:

| client | file |
|---|---|
| Claude Code, Codex, anything reading `.mcp.json` | `.mcp.json` |
| Cursor | `.cursor/mcp.json` |
| VS Code / Copilot | `.vscode/mcp.json` |
| opencode | `opencode.json` (merged) |

`--only claude` (or `--only cursor,vscode`) writes just the ones you name.

It also appends `.weave/` to `.gitignore`, prints the `claude mcp add` line, and adds a short
"Repo map (weave)" section to `CLAUDE.md` and `AGENTS.md` (created if missing, between
`<!-- weave:start -->` and `<!-- weave:end -->`). The section says when to use which tool in
the terms a task arrives in: `impact` before a rename or removal, `search` for a screen or a
behaviour grep cannot find, and to skip weave for a one-file edit. The agent eval found that
the server instructions alone did not change what agents reach for. `--no-instructions` skips
it.

`--upgrade` replaces only a stale `weave` entry or section. `--hooks` adds the gate at the end
of a turn: the Claude Code `Stop` hook in `.claude/settings.json`, and for opencode (and front
ends on it, such as OpenChamber) a plugin at `.opencode/plugins/weave.js`. On `session.idle`
the plugin runs `weave check`; when it fails with something new it shows a toast and sends the
failure back into the session, once per distinct failure.

For OpenChamber there is also an extension, [`extensions/openchamber/`](../extensions/openchamber/),
and it needs nothing else installed: it downloads the weave release for the machine (checked against
`checksums.txt`) unless a weave 0.8.0 or newer is already on `PATH`. It adds a rail panel with the
map (screens, endpoints, modules, tables, plain-word search, each item's neighbours, context and
impact), a Changes tab with the gate's verdict on the uncommitted change, a "weave gate" Work Status
section, "weave map" rows in the composer's @ menu, and a note that tells every session about weave.
After an agent turn that changed the code, it runs the gate and tells that session what broke,
once per failure. Add `https://github.com/michalbasisty/weave-openchamber`, this folder, or the
`weave-openchamber.zip` attached to each release in Settings → Extensions.

The server lists five tools: `context`, `impact`, `search`, `changed` and `verify`. In a
repo with `specs/changes/` it adds `plan`, `changes`, `task_done`, `task_reopen`,
`change_new` and `change_delete`. `remember`, `recall` and `status` are CLI and panel
features; they still answer if an agent calls them, and `weave mcp --all-tools` lists them.

Manual, if you prefer the absolute path (an MCP client spawns the server with its own
`PATH`):

```bash
claude mcp add weave -- /abs/path/weave mcp --root .
```

## What it extracts, and how exact it is

weave reads every JavaScript, TypeScript, Python, Go, Ruby, PHP, GraphQL, Prisma, JSON and Markdown file
except what git ignores (`.gitignore` at any depth, `.git/info/exclude`, global
excludes), so generated clients and build output never show up as modules.

| edge | source | confidence |
|---|---|---|
| `app.use('/api/v1/x', router)` + `router.get('/y')`, `app.get('/y')`, `usersRouter.post('/y')` → endpoint | Express mount table + router files | exact |
| `router.post("users.list", …)` in a file importing `@koa/router` → `POST /users.list` | Koa | exact |
| `app/api/x/route.ts` exporting `GET`/`POST` → endpoint | Next.js file routing | exact |
| `pages/api/x/[id].ts` with `req.method === "PUT"`, `!== "POST"` or `switch (req.method) { case "GET": … }`; `[...slug]` takes one segment or more, `[[...slug]]` none as well | Next.js pages router | exact |
| `app/x/page.tsx`, `pages/x.tsx` → page | Next.js file routing | exact |
| `app/routes/api.render.tsx`, `app/routes/api+/health.ts`, `_auth+/t.$team+/_index.tsx` → endpoint (loader/action) or page (default export) | Remix and React Router v7 file routes, flat and `+` folders | exact |
| `quotes: { list: procedure.query(…) }`, `list: publicProcedure.input(z…).query(…)` → `QUERY /api/trpc/quotes.list` | tRPC routers, across lines | exact |
| `team: teamRouter` + `find: findTeamsRoute` in other files → `QUERY /api/trpc/team.find` | tRPC routers split across files: aliases, nested objects, imported procedures | exact |
| `openapi.json` / `swagger.json` / named OpenAPI YAML / any `.json` with `openapi`+`paths` | any language's spec | exact |
| `@router.get("/items/{id}")` with `APIRouter(prefix=…)` and `include_router(…, prefix=…)` → `GET /items/:id` | FastAPI | exact |
| `@bp.route("/users/<int:id>", methods=[…])` with `Blueprint(url_prefix=…)` | Flask | exact |
| `path("api/", include("shop.urls"))`, `re_path(r'^tags/?$', …)`, `router.register(r'orders', …)` → `ANY /api/orders/` and `/api/orders/:pk/` | Django and Django REST framework URLconfs, following `include()` | exact |
| `v1 := r.Group("/api")`, `v1.GET("/users/:id")`, a group passed to `func Register(r *gin.RouterGroup)` | gin, echo, gorilla `PathPrefix` | exact |
| `r.Route("/orders", func(r chi.Router) { r.Get("/{id}", …) })`, `mux.HandleFunc("GET /reports/{id}", …)` | chi, net/http (Go 1.22 patterns) | exact |
| `scope :api`, `resources :articles, param: :slug, only: […]`, nested `resource :favorite`, `member`/`collection`, `get :feed, on: :collection`, `match … via:`, `devise_for` → endpoints at the controller's `def action` | Rails `config/routes.rb` | exact |
| `Route::get('users/{id}', 'UserController@show')`, `[X::class, 'm']`, `Route::resource`/`apiResource` with `only`/`except`, `Route::group(['prefix' => …])`, `Route::prefix(…)->group(…)`; `routes/api.php` under `/api` → endpoints at the controller method | Laravel `routes/*.php` | exact |
| your own wrapper, via `.weave/patterns.json` | one regex per rule | exact |
| `api.get('/orders')`, ``api.get(`/orders/${id}`)``, `fetch("/orders/" + id)`, `requests.post('/users')`, `apiClient.get('/x')` → endpoint | client call sites; any receiver named like an HTTP client (`api`, `http`, `client`, `request`, `fetch`, `agent`) | exact / inferred |
| ``api.put(`/tasks/${id}/${action}`)`` with `action: 'start' \| 'stop'` (inline or a `type` alias) → `PUT /tasks/:id/start` and `/stop` | a literal-union segment is one call per value; a value no route serves is a broken call. Untyped, a variable last segment over two or more fixed routes is a choice between them | exact / inferred |
| `fetch('https://api.github.com/…')` | a call to another host is not a contract with this repo and is never counted as broken | — |
| page → endpoint | `<Route>` + lazy imports + the component import graph | exact / inferred |
| `model` → `@@map` table, relations | `schema.prisma` | exact |
| `pgTable('users', …)` / `mysqlTable` / `sqliteTable` → table | Drizzle schema files | exact |
| `@Entity('users') class User` → table (default: snake_case class name) | TypeORM entities | exact |
| `class Article(db.Model): __tablename__ = 'article'` (default: snake_case), `class Order(models.Model)` with `Meta.db_table` (default: `app_model`), abstract bases skipped | SQLAlchemy, Flask-SQLAlchemy, Django models | exact |
| `type UserModel struct { gorm.Model … }`, `TableName()` (default: GORM's snake_case plural) | GORM structs | exact |
| `@Controller('users')` + `@Get(':id')` (+ `setGlobalPrefix`) → endpoint | NestJS controllers | exact |
| `fastify.get('/x')`, `fastify.route({ method, url })` → endpoint | Fastify | exact |
| `type Query { users }` (`.graphql`, `.gql`, `typeDefs`), `@Query()` / `@Mutation()`, `queryField('x')` → `QUERY /graphql/users` | GraphQL schemas, NestJS resolvers, Pothos / Nexus | exact |
| `` gql`query { users { id } }` `` → call to `QUERY /graphql/users`, only when the repo declares a schema | GraphQL client documents | exact |
| module → table | `prisma.<model>`, Drizzle `.from(users)` / `db.query.users`, TypeORM `Repository<User>`, `Article.query` / `Order.objects` / `select(Article)`, GORM `&UserModel{}` inside the module | exact |
| file → file importers | relative imports, tsconfig/jsconfig `paths`, workspace package names (`@acme/lib/x`) | exact |
| test → endpoint / page | e2e request calls, `page.goto` | exact / inferred |
| change → task → file | `tasks.md` Evidence paths | exact |

**An inferred edge is a lead, not a fact**, and the tool never hides which is which.

### Your own patterns

Every codebase has a wrapper the built-in extractors do not know: a NestJS decorator, a
generated client, `request('/x')`. `.weave/patterns.json` adds one regex per rule; capture
group 1 is the path, `method` is the verb (leave it out for any verb):

```json
{
  "routes": [
    { "match": "@Get\\(\\s*['\"]([^'\"]+)['\"]", "method": "GET" },
    { "match": "@Post\\(\\s*['\"]([^'\"]+)['\"]", "method": "POST" }
  ],
  "calls": [
    { "match": "request\\(\\s*['\"`](/[^'\"`]+)", "method": "GET" }
  ]
}
```

`routes` become endpoints, `calls` become call sites matched against them. A broken pattern
is skipped, never fatal, and the index rebuilds when the file changes. Check what it found
with `weave doctor`.

### Coverage is printed, not assumed

```
coverage
  route files   28/28 produced endpoints (100%)
  client calls  224/224 resolvable matched an endpoint (100%)
  routes        33/35 <Route> entries mapped (94%, 2 redirect)
  task files    87/87 parsed (100%)
  schema        46/46 models mapped to tables (Prisma, Drizzle, TypeORM)
  file routes   12/12 route files produced endpoints (100%)
  file pages    14/14 page files produced pages (100%)
  tRPC routers  4/4 parsed (100%)
  GAPS          1 file looks like a contract but produced nothing:
    packages/backend/src/modules/x/dynamic.routes.ts
```

When a file looks like a route file and yields no endpoints, it is named. That list is the
honest boundary of every answer weave gives.

## Enforcement

A gate has to run where the agent cannot skip it. `check` is a CLI with an exit code, not an
MCP tool the model chooses to call.

```bash
weave init --hooks       # one line in .claude/settings.json: the Stop hook
weave check              # no args: git diff against HEAD
weave check src/a.ts     # explicit files
weave check --against origin/main
weave check --strict-tests
weave check --format json
weave check --format sarif
```

`check` exits **0** when the change is clean, **1** on a broken contract, and **2** when it
could not run at all. Exit 2 is not a pass: an unreadable `--against` ref, a missing merge
base, no git for change discovery, or stale JUnit evidence all stop the gate with a
diagnostic instead of guessing.

JSON includes structured findings and the exit code. SARIF 2.1.0 includes source
locations where known and reports operational failures as tool execution notifications.
Text is the default; `--format markdown` and `--markdown` produce the PR report.

The Stop hook runs the same check. On a broken contract it exits 2 with the failing
`file:line` on stderr, which is what a Claude Code `Stop` hook hands back to the model. When
the gate could not run it exits 1 and records an `error` fire, so a broken input does not
block the turn as if the contract were broken:

```json
{ "hooks": { "Stop": [ { "hooks": [ { "type": "command", "command": "\"/abs/weave\" hook --root ." } ] } ] } }
```

Every hook run is recorded in `.weave/fires.jsonl`; `weave fires --since 7` reports how
often the gate ran, how often it failed, and what it caught.

**In CI**, this repository ships `action.yml`:

```yaml
permissions: { contents: read, pull-requests: write }   # write only for the PR comment
steps:
  - uses: actions/checkout@v4
    with: { fetch-depth: 0 }
  - uses: michalbasisty/weave@main
    with: { root: '.', strict-tests: 'true', against: origin/main, wiki: 'true' }
```

`fetch-depth: 0` is required when `against` is set: a shallow checkout has no merge base,
so `weave check` exits 2 rather than comparing against an incomplete history. The same
applies locally to `--against` refs that have not been fetched.

To upload findings to GitHub code scanning, add `security-events: write` to the
job permissions and set `sarif: 'true'` on the action. Upload is off by default.
It requires `root: '.'` and a nonempty `against` ref. Fork pull requests and
checks that could not run do not upload a report. Upload errors produce a warning
without changing the gate verdict. The `sarif-file` output gives the report path
when one was generated.

It builds the Go binary, indexes, checks, prints coverage, writes the report to the job
summary and, on a pull request, comments with each removed endpoint that is still called, the
line that calls it and the screens that reach that line:

| endpoint | called from | screens | did you mean |
|---|---|---|---|
| `GET /api/v1/orders` | `packages/web/src/pages/Orders.tsx:9` | `/orders` | `GET /api/v1/orders/history` |

Under the table is a Mermaid diagram of the blast radius, which GitHub renders in the comment:
the screens that call the endpoints the change declares (or, for a shared module, the endpoints
its importers call), those endpoints, the tables behind them (endpoint → module → model →
table), and each removed endpoint that is still called, in red, with a "did you mean" edge to
the closest route. "Closest" prefers a route the same change added under the same parent path
with the same method (`GET /orders` → `GET /orders/history`), then the nearest route by shape.
It shows at most 10 screens, 10 endpoints and 8 tables, plus a "+N more" node.

`comment: on-change` (the default) posts when the check fails or the change reaches an endpoint,
and then keeps that one comment current. `on-failure` posts only when the check fails. A run
that could not gate posts its diagnosis in either mode; `always` posts on every run, and
`false` never does. `weave check --markdown` prints the same report locally. With
`wiki: 'true'` fails a branch whose committed `docs/wiki` describes an older tree. It exits 1
when:

- a **removed endpoint is still called** — compared with the previous index's endpoint set;
- a changed file contains a call site that matches no endpoint;
- a requirement implemented in the changed files has a failing test in a **fresh** JUnit report;
- with `--strict-tests`, a touched endpoint has no test at all.

It exits 2 when it cannot judge the change:

- `--against` is unreadable, has unsupported control characters, is option-like, or has no
  merge base with `HEAD`;
- git is missing and no explicit files were named;
- the JUnit report is older than the changed source, so it proves neither a pass nor a fail;
- the index cannot be written (the markdown report still carries the marker and diagnosis).

It warns, without failing, when a requirement's text changed and the code was not re-checked,
when no spec change record names the changed files, or when a touched endpoint has no direct
test.

## Traceability

Three levels, weakest to strongest. None is required:

1. `Evidence: \`path\`` in `tasks.md` → change → task → file.
2. A stable id anywhere (`REQ-*`, `FR-*`, `NFR-*`) → task → requirement.
3. `// @req REQ-ORD-1` in the code → file → requirement, exact, survives renames.

Requirement text is hashed at index time. If it changes between indexes, every file and test
linked to it is reported as **suspect**.

`weave evidence` reads the JUnit XML your tests already produce and joins it to requirements
through the `@req` markers, so the answer is "a named test ran and reported a result", not
"the agent says so". A report older than the newest indexed source is stale: it exits 2 with
a freshness diagnostic instead of printing pass/fail lines from evidence that no longer
describes the tree.

```
evidence: 2/3 requirement(s) verified, 41 test case(s)
REQ-ORD-1        pass    2 test(s)  orders page loads
REQ-ORD-2        FAIL    1 test(s)  order status moves to shipped [fail]
REQ-ORD-3        no test           implemented via @req, never exercised
```

Enable it once per project:

```
vitest      npx vitest run --reporter=junit --outputFile=.weave/junit.xml
jest        npx jest --reporters=jest-junit   (JEST_JUNIT_OUTPUT_FILE=.weave/junit.xml)
playwright  npx playwright test --reporter=junit
phpunit     vendor/bin/phpunit --log-junit .weave/junit.xml
go          go test -json ./... | go-junit-report > .weave/junit.xml
```

## Carrying knowledge forward

Four small pieces, stored beside the graph (inside `.weave/`, never committed):

- **`delta [ref]`** (`changed` over MCP) compares the graph with a git ref or a saved
  `graph.json` and prints what was added, removed or moved — naming a removed endpoint the
  old graph still had callers for.
- **`grep <text>`** (`search(text: true)`) scans source lines instead of names; files that
  carry graph nodes rank first.
- **`remember --note "…" <file...>`** keeps a decision or gotcha next to the files it
  concerns; `context` returns it as `note … (not evidence)`, and `recall` lists it.
  A note that only says who owns a file (`Owner: …`, `Owned by …`) is not stored or shown,
  because CODEOWNERS and the map already say it; the same note twice is kept once.
  `weave memory --prune` removes such notes written before.
- **`gain [--since N]`** reads the receipt every MCP answer carries and reports total,
  median and p95 tokens by tool.

`context --depth code` is the one place a tool returns source: up to three 15-line windows at
the anchors, opt-in, capped by the same budget, and it refuses `.env`, keys, certificates and
anything outside the repo.

## Team learnings

Notes from `remember` are a local scratch pad. Learnings are the team's, and they are
committed: one short Markdown file per decision in `.weave/learnings/`, pinned to the parts of
the map it is about. `weave init` writes `.weave/*` and `!.weave/learnings/` to `.gitignore`,
so the cache stays out of git and the learnings go in (it replaces an older `.weave/` line,
which would ignore them).

```markdown
---
title: Screens fetch one order through getOrder, never with a raw call
kind: rule                        # rule, decision, warning, ruled-out or note
about: [web/src/api/orders.ts, table Order]
forbid-call: GET /api/orders/:id  # the gate fails a new call to this route…
from: web/src/pages/**            # …from these files (optional)
forbid-text: "from 'axios'"       # or a new line matching this regular expression…
in: web/src/pages/**              # …in these files (optional)
severity: warn                    # warn instead of failing (default: fail)
source: "PR #48, review by ana"   # quote values with a # or ": " in them
date: "2026-12-08"
---
The raw route skips the x-user header the http wrapper adds.
```

**What it is about.** `about` takes endpoints (`GET /api/orders`, `endpoint /orders/*`),
screens (`page /cart`), tables or models (`table Order`), modules (`module billing`) and
paths or globs (`apps/web/**`). In a route, `*` is one segment, `**` any number, and a
parameter in any router's spelling matches a parameter; the pattern may name the path's tail,
since the mount prefix is not always where you expect it.

**When it shows up.** Never on its own. `context` adds at most two `learned` lines, only for
learnings about what that file declares or calls; `impact` lists those about everything the
change reaches; `weave check` lists up to three as `learn` lines and the PR comment lists
them under "Team learnings this change touches". The eval showed that extra context costs
tokens on ordinary edits, so a learning that is not about what is being touched stays out.

**What the gate enforces.** A learning with `forbid-call` or `forbid-text` fails `weave
check` (or warns, with `severity: warn`) when the change *adds* a call or a line against it:
`FAIL learning "…": new call to GET /api/orders/:id at web/src/pages/Cart.tsx:5`. What was
already there is the team's known debt and is not judged again. The added lines are the git
diff of the change (an untracked file counts whole); named files with no git change count
whole. JSON and SARIF carry it as rule `learning-rule` with the learning's path. A learning
whose file cannot be read is a warning, never silently skipped.

**Seeding.** `weave learn seed` reads the last 300 commits and 30 merged pull requests and
writes drafts: reverts become "Tried and reverted: …", a commit sentence that forbids
something ("Do not retry a 4xx…") becomes a decision, and a review comment that gives a rule
becomes one, ranked higher when reviewers raised it on more than one PR. Each is pinned to the
files it came from that still exist. Pull requests need the GitHub CLI (`gh`), signed in.
Drafts (`status: draft`) stay out of context and the gate until someone accepts them with
`weave learn accept`, the Learnings view of `weave serve`, or the OpenChamber panel.

## Design rules

- **No new spec format.** It uses whatever exists — `[Satisfies:]`, `REQ-` ids, or the
  `Evidence:` paths most task files already carry.
- **No parsers per language.** A language it does not cover degrades to "no nodes", never to
  wrong nodes.
- **No database, no daemon.** One file, rebuilt on demand. `serve` is optional and loopback.
- **Budgeted output.** Every tool has a cap.

## Test

The module requires **Go 1.25 or newer**: spec reads and writes use `os.Root`, which is
what keeps them inside the repo when a directory is swapped for a link. The CI test job
reads the version from `go.mod`.

```bash
go test ./...                    # unit, golden and integration suites
go test ./test/integration -v    # the binary, end to end
```

The integration suite builds the real binary and drives it on a miniature Express + Prisma +
React fixture: index, context, impact, search, grep, notes, delta, the gate failing on a
renamed route, the Stop hook, explore, wiki, MCP, gain and init.

## Known limits

- Express, Fastify, NestJS, Next.js, Remix / React Router v7 file routes, React Router
  `<Route>` tables, tRPC routers, GraphQL and OpenAPI JSON specs; FastAPI, Flask, Django and
  Django REST framework; gin, echo, chi, gorilla and net/http; Rails and Laravel route files;
  Prisma, Drizzle, TypeORM, SQLAlchemy, Django and GORM tables. Rails and Laravel models
  (ActiveRecord, Eloquent) are not read yet, Rails `concern`s and `constraints` blocks are read
  through without their own effect, and a Go router mounted through a variable (`r.Mount("/api", api())`) loses its prefix. SvelteKit needs a `.weave/patterns.json` rule (see [Your own patterns](#your-own-patterns)); the coverage block
  names what was skipped.
- OpenAPI JSON and named YAML specs are read up to 4 MB. Invalid or unsupported YAML is
  reported in coverage instead of being guessed at.
- Importers are one hop deep, and `impact` reads the endpoints those importers call so a
  shared client is not called isolated — it does not walk the full transitive tree.
- No incremental indexing: a rebuild re-reads every file, fine to ~5k files. `delta`
  compares graphs, so a column-only schema edit shows nothing.
- `untested` means "no direct test reference" — e2e that drives the UI by clicking does not
  count.
- On Windows, the very first run of a freshly built unsigned binary can take a few seconds
  while antivirus scans it. Linux CI does not see it.
- The panel's file, spec and review-ledger reads and writes are contained with
  `os.Root`: a component swapped for a symlink or junction after the check cannot
  redirect them. `os.Root` follows a relative link that stays inside its root, but
  refuses an absolute link target and, on Windows, every junction even when it points
  inside the repo — stricter than the old resolved-path check, so an in-repo layout
  that relies on such links under `specs/` or `.weave/` is refused, not followed. A
  save replaces the file with a same-directory rename — atomic on POSIX, but Windows
  makes no such guarantee, and a handle held open on the target can make the rename
  fail; the save reports that instead of falling back to an in-place write. Junction
  escapes are covered by tests on Windows; file symlinks need a privilege there, so
  those tests skip without it.
- Spec and task writers serialize on an exclusive `<file>.lock`. A lock is never
  removed automatically: an abandoned lock and a live writer look the same to another
  process, and stealing a live lock could silently drop its update. To recover a lock,
  stop all CLI, panel and MCP writers and prevent them from restarting, then run
  `weave spec unlock specs/path/to/file.md --confirm-stopped`. The command cannot
  verify that writers are stopped. Do not use it while any writer may be active.
- The review ledger is append-only and read as a bounded tail (256 KB) through the
  confined repo handle: only complete trailing lines are parsed, so a history of any
  total length still yields its newest marks instead of reading as empty.
