# Documentation Site

## Mission and Audience

Shisho's documentation helps readers decide whether Shisho fits their library, deploy it safely, operate it confidently, and use its supported extension points. Write for these audiences in priority order:

1. Prospective deployers evaluating Shisho
2. Operators and administrators responsible for an installation
3. Regular users managing and reading books
4. Readers configuring integrations
5. Plugin developers

Lead with the reader's task and the consequence of each choice. The docs are a product manual, not a record of the codebase.

## Information Architecture

`website/sidebars.ts` alone sets navigation and order; its comments give the ordering rules, and `website/sidebars.test.ts` fails when a page is neither in it nor in `website/legacyDocs.ts`. Place every new page where its intended reader would seek it, never at the bottom by default. Optional or niche does not mean last. If a page changes a category's purpose or audience, reconsider the architecture instead of forcing it into the nearest directory.

## Editorial Policy

### Inclusion Test

The question for every addition is whether a reader would act differently without it: decide whether Shisho fits, set something up, complete a task, pick a setting, avoid losing data or access, or recover from a failure. Being true, shipped, and visible to a user is not enough, and neither is how much work the change took.

Document a fact only when all five statements are true:

1. It is shipped in the version being documented.
2. Leaving it out would cost a reader something: a wrong decision, a failed setup or task, lost data or access, or time spent on behavior that looks like a bug.
3. The interface does not already make it clear.
4. It has one canonical page that owns the fact.
5. It describes a stable behavior or public contract that readers can rely on.

If one statement is false, leave the detail out. A detail that fails the second belongs in a test, a code comment, or the PR description instead.

Complete references stay complete: the configuration page, the plugin contract, and the sidecar schema list every setting, field, and API, including ones the interface also shows. A warning before a destructive or security-sensitive step stays even when the interface also warns.

### Common Overreach

Feature and fix PRs tend to describe their own behavior in full. These are the recurring shapes, each with what to write instead:

- **Precedence rules and algorithms** ("the first rule that fits decides... otherwise... otherwise"): state the outcome the reader relies on in a sentence. The rule order lives in code and tests.
- **Timings and thresholds the reader can't change**, such as debounce windows, retry intervals, session gaps, and refresh cadence: leave them out. Give a number only when it is a setting, or a limit the reader will hit and plan around.
- **Exhaustive lists of what the server sends or a file contains**, such as response headers, media types, characters stripped from filenames, routes a client follows on its own, or every field of a payload: leave them out unless an operator configures or checks against them.
- **Edge cases and tie-breakers**: keep one only when hitting it costs data, access, or work, or when readers commonly hit it. A symptom readers report goes in Troubleshooting.
- **Restating the interface**: tooltips, error banners, what hovering shows, keyboard focus, or a bulk action that does what the single action does for each selected item.
- **Upgrade and migration effects** ("a file scanned by an older version", "after upgrading", "as before"): these go in the PR body, under `## BREAKING CHANGES` when operators must act or `## NOTICES` when they only need to know, which become the release notes. A page describes the current version only, except a Troubleshooting entry for a symptom that data from an older version still causes.
- **Internal vocabulary**: a `CONTEXT.md` term appears in the docs only when the interface shows it. Otherwise describe the behavior in plain words.
- **The reason behind a behavior** when the reason doesn't tell the reader what to do ("because KOReader recognizes downloads by...").

### Documenting a Change

A feature's docs say what it is for, how to use it, and what can go wrong. Its spec, acceptance criteria, and edge-case behavior belong in tests, not on the page. Most changes need a sentence or a table row, not a section. A bug fix touches the docs only when they described the bug, a workaround for it, or a limit the fix removes.

Before adding a paragraph, read the section it lands in as its reader would. If the section's main point no longer comes first, condense what is there before adding more.

### Exclusions

Do not publish:

- Roadmaps, planned features, speculation, or design proposals
- Internal architecture that does not change a supported user task
- Database schemas, package layout, migration details, or test implementation
- Unsupported endpoints, private APIs, or incidental implementation behavior
- Changelog-style narration of how a feature evolved
- Links to any `AGENTS.md` as user documentation

Link to an external technical source only when it is part of a supported contract or necessary context.

### Pages, Sections, and Categories

Create a page when a task has a distinct reader goal, enough durable content to stand alone, and a useful URL to link from support or the interface. Add a section when the material supports the same goal and audience as its parent page. Create or change a category only when several pages share a clear audience and purpose that the current architecture cannot express. Do not create landing pages that only repeat the sidebar.

Split mixed-audience content. Put operator setup and security decisions in Administration, daily workflows in Using Shisho, integration setup in Integrations, and plugin contracts in Developer. Cross-link at the decision point rather than copying instructions.

### Technical Detail

Include enough technical detail for a reader to make a decision, verify state, or recover from failure, and no more. Where a detail is needed, prefer exact supported values, paths, and UI labels. That a behavior is observable does not earn it a place: omit any detail, observable or not, that does not alter those actions.

Do not infer behavior from a type name, route, or implementation alone. Verify user-facing claims against the interface, configuration reference, tests, and implementation as needed. Do not invent commands, recovery behavior, compatibility, defaults, or guarantees.

### Canonical Ownership

Every fact has one canonical owner. Other pages summarize only the context needed to route the reader, then link to the owner. The homepage evaluates and routes; it is not the canonical deployment guide. Troubleshooting diagnoses and routes; it does not become a second configuration reference.

Before adding content, search current docs for the concept and choose the owner. When moving content, update inbound links and remove stale copies. Repeated text that can drift is a defect.

### UI Writing

Use the exact current UI label and path, with bold text for controls and navigation. Describe navigation with `>` separators, for example **Settings > Libraries**. State required permissions when access may differ by role. Do not claim an action is automatic when it requires a setting, plugin, job, or user choice.

### Destructive and Security-Sensitive Actions

Place a warning immediately before a destructive or security-sensitive step. State:

- What data, files, credentials, or access can change
- Whether the action is reversible
- What the reader should back up or verify first
- The safest alternative when one exists

Never bury file moves, deletion, permission expansion, secret rotation, remote access, or cache removal in a general note. Distinguish database deletion from files on disk. Distinguish read access from write access. Do not print real secrets in examples.

### Troubleshooting Format

Troubleshooting entries use this order:

1. **Symptom**: what the reader observes
2. **Likely cause**: the smallest set of supported explanations
3. **Verify**: a safe observation that separates those explanations
4. **Fix**: the least destructive supported correction, with a link to the canonical page

Do not start with broad cleanup or deletion. Preserve evidence such as job logs and current-session server logs until the cause is understood.

### Titles, Links, and URLs

Page titles use Title Case. Capitalize principal words and lowercase articles, coordinating conjunctions, and short prepositions. Preserve branded casing such as eReader, iPhone, and macOS.

When changing a title, grep current docs for its old display text and update references. Preserve an established URL unless a redirect is deliberately added and verified. Prefer relative links between docs. Use fragment links only after checking the rendered heading ID. Broken links fail the Docusaurus build.

## Versioned Docs

Current work belongs in `website/docs/` and `website/sidebars.ts`. `website/versioned_docs/` and `website/versioned_sidebars/` are frozen snapshots that `scripts/release.sh` takes at each release; never edit them to backport current behavior. Correct a versioned page only when it was factually wrong for that release, as an explicit maintenance task.

### Linking to Unreleased Pages from Site Pages

`/docs/<id>` serves the latest released snapshot, and the build fails when a page in `website/src/pages/` links to a doc that snapshot does not contain yet. A doc added since the last release exists only at `/docs/unreleased/<id>` until the next release. Links inside `website/docs/` are unaffected because they resolve within the same version.

Do not hardcode `/docs/unreleased/<id>` in a site page, and do not add the page to `versioned_docs/` to satisfy the check. Either wait for the next release and then link `/docs/<id>`, or resolve the path at runtime with a small hook built on `useVersions()` and `useLatestVersion()` from `@docusaurus/plugin-content-docs/client`, and open a follow-up issue to delete it after the release.

## Verifying a Docs Change

Run `cd website && pnpm build` (it catches broken links) and, when theme or navigation behavior changes, `mise e2e:docs`. Deployment belongs to `.github/workflows/docs.yml`; never run `docusaurus deploy` by hand.

## Theme Gotchas

- Use `background-image`, not the `background` shorthand, for gradients clipped to text. The production CSS pipeline adds Display P3 overrides, and an overriding shorthand resets `background-clip` while the text stays transparent, so the bug shows only in production builds.
- Write `backdrop-filter` without the `-webkit-` copy; the build adds the prefix. When a rule lists both, the production minifier keeps only the prefixed one, so Chromium silently loses the filter.
- The root `.gitignore` ignores macOS `Icon` files, which also matches swizzled `Icon/` directories. Add an exception there before creating another one, or Git silently ignores it.
