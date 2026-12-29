# AGENTS.md

Guidance for coding agents (Claude Code, Codex, Pi, etc.) working in this repository.

## How the instructions are organized

- **This file**: rules every task needs.
- **Subdirectory `AGENTS.md` files**: rules most tasks in that directory need. Some harnesses load them automatically and some do not, so before editing files in a directory listed below, read its `AGENTS.md` yourself.
- **Topic docs in `docs/agents/`**: reference for one area. Each is reached by a pointer line that says when to read it; read it when the trigger matches your change.
- **`CODING_STANDARDS.md`**: review-time judgement rules. The code-review Standards reviewer reads it and the files it points to.
- **Lint and tests**: mechanical rules are enforced by golangci-lint, ESLint, `scripts/check-emdash.sh`, and invariant tests. Their messages say what to do instead, so these docs only name them.

| Location | Covers |
|----------|--------|
| `pkg/AGENTS.md` | Go backend: Echo handlers, Bun ORM, workers |
| `app/AGENTS.md` | React frontend: Tanstack Query, components, UI patterns |
| `pkg/plugins/AGENTS.md` | Plugin system: Goja runtime, hooks, host APIs, manifests |
| `pkg/epub/AGENTS.md` | EPUB format: parsing and generation |
| `pkg/cbz/AGENTS.md` | CBZ format: ComicInfo.xml, page order |
| `pkg/covers/AGENTS.md` | Cover serving and the shared thumbnail cache |
| `pkg/kepub/AGENTS.md` | KePub conversion from EPUB |
| `pkg/mp4/AGENTS.md` | M4B format: reading, rewriting, chapters |
| `pkg/pdf/AGENTS.md` | PDF format: pdfcpu and PDFium, page numbering |
| `pkg/events/AGENTS.md` | Server-sent events broker and stream |
| `website/AGENTS.md` | Docs site: Docusaurus, versioning, deployment |
| `e2e/AGENTS.md` | E2E testing: Playwright, per-browser isolation, fixtures |
| `tools/gotestsplit/AGENTS.md` | Timing-aware Go test sharding |
| `tools/koreaderharness/AGENTS.md` | Headless KOReader for QA of KOReader sync |
| `koreader-plugin/AGENTS.md` | The KOReader plugin: Lua modules, Lua unit tests, protocol |
| `mobile/AGENTS.md` | The Shisho app: the iOS and Android projects, generated Swift and Kotlin API types, Maestro harness |

Repo-wide topic docs:

- Read `docs/agents/docker-and-deploy.md` before changing the `Dockerfile`, image smoke tests, the release or demo workflows, the server listener or frontend serving, or anything under `demo/`.
- Read `docs/agents/dev-servers.md` before adding or changing a `mise start*` or `mise docs` task, or anything that picks a dev port or names the session cookie.
- Read `docs/agents/releases.md` before writing a breaking change's upgrade notes or a notice, cutting a release, or changing `scripts/`, the release workflow, how TestFlight or Google Play builds are made, or the app's store releases (`tools/appstore`, `tools/playstore`, `tools/internal/apprelease`, `mobile/store`, the screenshots).

## Adding to these files

Instruction files hold two kinds of content, and nothing else:

- **How and why things are done, when it applies across the codebase.** A rule about one function or file goes in a comment at that code, where the agent editing it will see it. A doc earns a rule when the trap fires while writing new code elsewhere (a new delete endpoint must reindex search; a new route family must be classified for Demo Mode), so no comment would be read in time.
- **Guidance that keeps agents out of traps and rabbit holes**: the wrong turn and the right one.

Never copy what the code or config already holds: no lists of files, components, endpoints, fields, ports, or defaults, and no values that change when the code does. Where agents are known to look in the wrong place, name the right lookup (the file, command, or test), not its result. If a rule is mechanical, enforce it with a lint rule or test and keep at most a one-line pointer. Judgement rules for reviewers go in `CODING_STANDARDS.md` or the files it points to; bug history (what used to happen, PR numbers) goes in the commit message. `scripts/check-docrefs.sh` fails when a doc names a path or identifier that no longer exists; when a change makes a line wrong, fix or delete it in the same change.

## Subagent instructions

When dispatching subagents (implementation, review, or anything else), include this in the prompt:

> Read the root AGENTS.md, the AGENTS.md of every directory you will touch, and each topic doc whose pointer trigger matches your change. Reviewers also read CODING_STANDARDS.md and the standards files it points to for the touched areas. Violations of these rules are review failures.

## Critical gotchas

- **`mise tygo` printing "skipping, outputs are up-to-date" is normal**: mise compares source and output timestamps. Still run `mise tygo` yourself, especially in worktrees where `mise start` is not running.
- **Request binding must use structs**, never a slice or array: the custom binder runs mold and validator, which only handle structs.
- **API types are generated from Go via tygo**: Go is the single source of truth for every request and response shape, so there are no anonymous responses and no hand-written TS types. Rules are under "API Conventions" in `pkg/AGENTS.md`; rationale in ADR 0004.
- **JSON fields are `snake_case`**, except the plugin manifest and repository-index passthrough fields.
- **Cover, page, download, and stream URLs come from helpers in `app/utils`**: image endpoints are cached as immutable and rely on a `?v=` key. ESLint rejects literal URLs; "Image URLs" in `app/AGENTS.md` explains the keys.
- **The plugin SDK in `packages/plugin-sdk/` must stay in sync with Go plugin types without breaking changes.** `pkg/plugins/sdk_sync_test.go` checks most of it; the rest is under "Plugin SDK" in `pkg/plugins/AGENTS.md`.

## Development commands

All tasks are in `mise.toml` (`mise tasks` lists them). The ones with non-obvious behavior:

- `mise setup` installs tools and dependencies and generates types. Run it after creating a worktree.
- `mise start` runs the API with hot reload plus Vite. Several worktrees can run it at once, so each server may land on a different port than usual: read the URL it prints.
- `mise start:qa` runs a throwaway server with the web app and seeded test books, deleted when it stops, on the same port each run when that port is free. QA against it rather than the dev database, which someone else may be using. `mise start:qa -- -empty` starts it before Setup with the Library watcher on, `-plugin-index URL` reads the official plugin index from another URL, such as a test index on a branch of the plugins repository, `-version 0.14.0` has the server report an older version, so plugins that need a newer one aren't offered, and `-body-limit 1` adds an address that refuses request bodies over 1 MB, as a proxy in front of Shisho can. It also prints a folder of files to try uploading.
- `mise build` is the only way to refresh the frontend embedded in the binary; `pnpm build` alone does not. Never overwrite the tracked `pkg/frontend/dist/placeholder.html` with build output: it lets plain `go build` and `go test ./...` work without a frontend build.

### Focused checks

**Before every push or PR, rerun the relevant tests and lint the changed files or packages.** Check the final edits, including review fixes and conflict resolutions, and cover affected callers. When fixing a CI failure, include the failing test or lint rule. Push once the focused checks pass.

Keep local checks focused. CI runs the full suite across jobs, including everything in `mise check:quiet`. Reserve that command for reproducing a full run locally. It serializes across worktrees with `flock` (`brew install flock` on macOS).

Choose checks by what changed. Separate mise tasks with `:::` (`mise lint test` passes `test` to the linter and silently skips the tests).

- Go → run `mise test:go ./path/to/package` and `mise lint:go ./path/to/package` for the affected packages. These tasks limit local concurrency so other worktrees have room to run. To narrow tests while iterating, use `mise test:go -- -run TestName ./path/to/package`. For edits to API types or tool versions, include `mise lint:apptypes` or `mise lint:versions` respectively.
- Frontend → `mise tygo`, then `pnpm test:unit <test-file>`, `pnpm exec eslint <changed-files>` and `pnpm exec prettier --check <changed-files>`. When changing shared types or component props, check affected callers with `pnpm exec tsc -b --noEmit`.
- New text → `mise lint:emdash`. For edits to agent instructions or paths they reference, also run `mise lint:docrefs`.
- Scripts under `scripts/` → `mise test:scripts`.
- Migrations → also `mise db:rollback && mise db:migrate`. `db:rollback` rolls back the last migration group, so the round trip only checks your migration when it is alone in its group. Run `mise db:migrate` before adding the migration so it lands in a group of its own. If `mise start` applied every migration as one group, the rollback runs every down, including the initial schema's, which drops every table.
- KOReader sync (`pkg/koreader`, document hashes) → also `mise test:koreader`, which needs Docker.
- EPUB or KePub generation (`pkg/filegen`) → also `mise test:epubcheck`, which runs the tests that validate generated files with epubcheck.
- The Shisho app, its Device surface (`pkg/shishoapp`), or API types → see “Checks” in `mobile/AGENTS.md`. CI runs Android when needed.
- Web or documentation theme E2E flows → `pnpm e2e:chromium <spec>` or `pnpm e2e:docs <spec>` for the affected specs.

After pushing a PR from this repository, check `scripts/app-changes.sh origin/master` even for server or tooling changes. If it prints `true`, start `mise ios:signoff` on the pushed commit on macOS while CI runs. See “iOS signoff” in `mobile/AGENTS.md` for the hosted alternative and exceptions.

**`package.json` dependency split is for Docker, not Node semantics**: `dependencies` holds everything `pnpm build` needs, including build tools and `@types/*`; `devDependencies` holds only test and lint tools, so the Dockerfile can `pnpm install --prod`. Place new packages by that rule.

## Docs and config must move with behavior

- **`website/docs/` holds only what an operator of Shisho needs to know**: how to deploy, configure, use, troubleshoot, or extend it through the supported plugin contract. A change that alters what an operator does, decides, or must watch out for updates the page that owns that fact, in the same change, and plans for such changes include a docs task. Most changes need a sentence, not a section, and a bug fix usually needs none. How the feature works inside (endpoints the UI calls, the data model, package layout, rule order, timings, edge cases) stays out, however large the change, and so do upgrade effects, which go in the PR body. Read `website/AGENTS.md` before editing the site; its inclusion test decides what belongs.
- **A new field in `config.Config`** (`pkg/config/config.go`) also updates `shisho.example.yaml` (field, env var, default, description), `website/docs/configuration.md`, and the Server Settings page in `app/components/pages/AdminSettings.tsx`. The yaml file and the docs page stay complete references; the few exempt fields say so in their comments. Validation and env parsing are under "Config" in `pkg/AGENTS.md`.

## User-facing copy

**Never use "read" or "reading" as a noun for a record**, in the app, plugin strings, server messages, and `website/docs/`: "this read is deleted" and "the reading held for it" read as confusing. Name the record by its `CONTEXT.md` term, such as Read-through or Reading Session, or say plainly what it is, such as reading history or a status. The verb and activity senses are fine ("Last read 5 days ago", "Mark as read", "No reading on this day").

## Tool versions

`mise.toml` is the source of truth for tool versions, but Docker does not use mise, so a bump also updates the copies in the `Dockerfile` and `package.json`; `mise lint` (`tools/checkversions`) names any that disagree.

## Testing

- Go tests get their database from `testdb.New(t)` (`pkg/testutils/testdb`), or `testdb.NewShared(t)` when the code under test queries from several goroutines at once, as the worker does; don't copy a `setupTestDB` into a package. Only migration tests that need an older schema open their own.
- To watch a test's queries, attach the hook with `testdb.AddQueryHook(t, db, hook)`. The deprecation warning on `db.AddQueryHook` suggests bun's `WithQueryHook`, but that returns a copy the services under test never use.
- Run Go tests through `mise test:go` for selected packages or `mise test` for the full suite. Both set the time zone and test environment the suite expects.
- New Go tests call `t.Parallel()` as their first line, unless they touch shared global state: `pkg/config` tests mutate global config, and `pkg/plugins/AGENTS.md` lists the plugin tests that can't run in parallel.
- **Tests make their files when they run**, as `internal/testgen` does. Commit a binary fixture only when nothing a test can run is able to make it, such as RARs that need RARLAB's tool, keep it as small as the case allows, and put a note beside it with why and the exact command (`internal/testgen/testdata/rar/README.md`).
- **Bug fixes and features follow Red-Green-Refactor**, in sequence: write the test and watch it fail, implement until it passes, then clean up with the tests still passing. A test never seen failing proves nothing.

## Git conventions

Commit subjects and PR titles use `[{Category}] {Change description}`. Categories drive the changelog: `[Frontend]`, `[Backend]`, `[Feature]`, `[Feat]` → Features; `[Fix]` → Bug Fixes; `[Docs]`, `[Doc]` → Documentation; `[Test]`, `[E2E]` → Testing; `[CI]`, `[CD]` → CI/CD; anything else → Other. `[Release]` commits are left out of the server's release notes and the app's What's New, so only the release tooling's own commits use it.

**Watch CI by run id** (`gh run view $RUN_ID --json jobs`), not by PR: `gh pr checks` follows the latest commit, and `gh run view` reports a run as in progress until the whole workflow finishes.

**Breaking changes carry two markers**: `!` after the category in the PR title (`[Fix]! Replace ENVIRONMENT=test with SHISHO_TEST_MODE`), and a `## BREAKING CHANGES` section in the PR body with one upgrade-note bullet per change. A change is breaking only when it affects someone outside the codebase, meaning an operator who must act before or after upgrading or an end user whose existing setup stops working. Examples, not a complete list: a renamed or removed config key or env var, a changed default, a removed, renamed, or changed route or field that an external client relies on (OPDS readers, Kobo devices, scripts against the API), a URL users save or hand out (OPDS, Kobo, eReader browser, Share Links), a change to the plugin contract (hooks, host APIs, manifest fields), new startup validation that can refuse an existing config, or a sidecar change that leaves existing sidecars unread. Routes and fields that only Shisho's own frontend calls ship in the same binary, so changing them is not breaking. The Shisho app ships separately, so its Device surface and every `/api` route behind an app capability the server lists are a contract (ADR 0020): add to them, or list a new capability, but never change or remove what a released server already offers without bumping the app protocol and keeping the old one working. Neither is a new built-in file extension: the plugin contract says the set can grow and that plugin file parsers yield to it (ADR 0019). Nor is renaming or moving files in a library with Organize file structure on: Shisho owns that layout, so a change to it is a notice. The PR body is the only place to write the notes; `docs/agents/releases.md` covers how they reach the changelog. Reviewers treat a breaking change missing either marker as a review failure.

**Notices are heads-ups that ask nothing of the operator**: a `## NOTICES` section in the PR body, one bullet per notice, and no title marker. Use one for an upgrade effect an operator would want to hear about before upgrading but need not act on, such as a Docker image that grows noticeably, files the next organize renames or moves, a first start or scan that runs much longer while a migration or backfill finishes, or files the first scan removes because Shisho should never have imported them. If anyone has to do something, it is a breaking change instead, never a notice. A PR can carry both sections. Ordinary changes need neither: the release notes already list every PR by its title.

## Database

Schema rules (foreign key actions and indexes, table naming, case-insensitive lookups) are enforced by `pkg/migrations/schema_invariants_test.go`, whose failures say what to do.

Not enforced, so read these:

- **The authors/narrators table is `persons`, not `people`**, even though the package is `pkg/people` and the model is `models.Person`.
- **Column `DEFAULT`s never apply when Bun inserts a zero `time.Time` into a field without `nullzero`**: Bun writes `0001-01-01 00:00:00`. Set `CreatedAt`/`UpdatedAt` explicitly on insert or tag the field `bun:",nullzero,notnull,default:current_timestamp"`. Updates that list `updated_at` in `Column(...)` write whatever the struct holds, so set `UpdatedAt = time.Now()` first.
- **`nullzero` on a non-pointer field writes NULL for its zero value**, which a `NOT NULL` column rejects. Use it only where zero is invalid (IDs, required names, 1-based sort orders), not where zero is real, like the size of an empty file.
- **SQLite table rebuilds use the helpers in `pkg/migrations/rebuild.go`**, never a hand-rolled copy. `INSERT ... SELECT *` matches columns by position, so a later migration that reorders the table shifts values into the wrong columns. With `PRAGMA foreign_keys=ON`, `DROP TABLE` on a parent cascades deletes into every child, and the pragma is a no-op inside a transaction.
- **`database/sql` replaces a connection whose query is canceled mid-statement.** Connection pragmas apply per connection, so a test that opens its own database uses `pkg/sqliteconn.NewConnector` as `database.New` and `testdb.New(t)` do. An in-memory database also has to outlive the discarded connection, which capping the pool does not do; `testdb` handles both, so prefer it to opening your own.
- **CASCADE does not clean up FTS indexes or the links that say which rows copied a deleted entity.** Collect affected ids with `searchService.CollectAffected` before the delete and `defer searchService.ReindexAffected` after it; see `docs/agents/backend/search-fts.md`.

## Agent skills

- **Issue tracker**: GitHub Issues on `shishobooks/shisho`. See `docs/agents/issue-tracker.md`.
- **Triage labels**: see `docs/agents/triage-labels.md`.
- **Domain docs**: single-context layout. See `docs/agents/domain.md`.
- **Adding, removing, or significantly changing a metadata field** on books or files: follow `.claude/skills/metadata-field/SKILL.md`, because the field touches many places and agents miss some.
