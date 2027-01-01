# Public Demo

This directory holds everything that turns a Shisho release into the read-only Public Demo at `https://demo.shishobooks.com`. It contains no application code.

| File                            | Purpose                                                                                                            |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `Dockerfile`                    | Derived image: `FROM ghcr.io/shishobooks/shisho:<release>` plus the Demo Corpus copied in, with `DEMO_MODE=true`.  |
| `fly.toml`                      | Fly.io app config: one `shared-cpu-1x` 512 MB Machine that suspends when idle.                                     |
| `../.github/workflows/demo.yml` | Deploys when the Release workflow calls it, on manual dispatch, and when the corpus repository pushes to `master`. |

The media, covers, sidecars, prepared database, and credits live in the separate data repository [`shishobooks/demo-corpus`](https://github.com/shishobooks/demo-corpus), along with everything for authoring them: the authoring Compose file pinned to the release the database is migrated to, the build script, and the authoring loop in its `README.md`. Corpus changes, release bumps included, need no change here. Media never enters this repository. The vocabulary (Demo Mode, Public Demo, Demo Corpus) is defined in `CONTEXT.md`, and the full specification is issue #473.

## How a deploy works

1. The Release workflow calls `demo.yml` after the GitHub release and the Docker manifest are published, passing the tag. A `release: published` trigger would not work here: GoReleaser creates the release with the default `GITHUB_TOKEN`, and GitHub does not start workflows from events that token causes. Prereleases (tags containing `-`) are skipped.
2. `demo.yml` checks out this repository and `shishobooks/demo-corpus@master` into `demo/corpus` (gitignored), then resolves the release: the passed or entered `version`, or the latest release for a corpus push.
3. It refuses any tag older than `DEMO_MIN_VERSION` in the workflow. Older releases ignore `DEMO_MODE` and would come up fully writable with the admin password that the corpus publishes.
4. `flyctl deploy` builds `demo/Dockerfile` on Fly's remote builder with the corpus in the build context and rolls the single Machine. The multi-arch manifest tag carries no `v` prefix (`0.0.51`, not `v0.0.51`), so the workflow strips it. Nothing is downloaded at Machine start; the database and media are already in the image.

Demo Mode itself (write-rejecting middleware, skipped workers and plugins, hidden downloads) is application behavior. See `docs/agents/backend/demo-mode.md` and `website/docs/configuration.md`.

## Redeploying manually

- From GitHub: run the **Demo** workflow (`gh workflow run demo.yml`, optionally `-f version=v0.0.51`). Without a version it deploys the latest release with the current corpus.
- From a machine with `flyctl` signed in:

  ```sh
  git clone https://github.com/shishobooks/demo-corpus.git demo/corpus
  cd demo
  flyctl deploy --config fly.toml --dockerfile Dockerfile --build-arg SHISHO_VERSION=0.0.51 --remote-only --ha=false
  ```

  `--ha=false` keeps the app at one Machine. Fly otherwise creates two on a fresh app.

## Rotating `JWT_SECRET`

The secret only signs visitor sessions; rotating it signs everyone out and nothing else.

```sh
fly secrets set JWT_SECRET="$(openssl rand -hex 32)" --app shisho-demo
```

Setting a secret restarts the Machine, so no redeploy is needed.

## One-time operator setup

These steps need a Fly.io account, DNS access for `shishobooks.com`, and admin rights on both GitHub repositories. Each is idempotent enough to re-run.

1. Sign in and create the app in your Fly organization:

   ```sh
   fly auth login
   fly apps create shisho-demo
   ```

2. Set the session-signing secret:

   ```sh
   fly secrets set JWT_SECRET="$(openssl rand -hex 32)" --app shisho-demo
   ```

3. Create an app-scoped deploy token and store it as `FLY_API_TOKEN` in this repository's Actions secrets:

   ```sh
   fly tokens create deploy --app shisho-demo --name "github-actions demo deploy" --expiry 8760h
   gh secret set FLY_API_TOKEN --repo shishobooks/shisho
   ```

4. Create a fine-grained GitHub token so the corpus repository can trigger deploys here. On <https://github.com/settings/personal-access-tokens/new>, grant it access to only `shishobooks/shisho` with **Contents: read and write** (the permission `repository_dispatch` requires). Store it in the corpus repository:

   ```sh
   gh secret set SHISHO_DISPATCH_TOKEN --repo shishobooks/demo-corpus
   ```

5. Make sure a release that includes Demo Mode exists. Cut one with `mise release <version>` from `master`; the Release workflow publishes the image and then deploys the demo. Do this before the next step: the workflow refuses anything older than `DEMO_MIN_VERSION`, so an early corpus push or manual run fails instead of deploying a writable instance.

6. If the release did not already deploy, run `gh workflow run demo.yml` so the app has a Machine, then point DNS at it: a `CNAME` record for `demo` to `shisho-demo.fly.dev`.

7. Issue the certificate and wait for it to validate:

   ```sh
   fly certs add demo.shishobooks.com --app shisho-demo
   fly certs check demo.shishobooks.com --app shisho-demo
   ```

## Cost and safety notes

- A suspended Machine is billed as storage only. Fly has no billing alerts, so glance at the bill monthly. If cold starts are annoying, set `min_machines_running = 1` in `fly.toml`.
- PDF pages render through pdfium in WASM. If `fly logs` shows out-of-memory kills during a PDF reading session, raise `memory` in `fly.toml` to 1 GB (Machines under 2 GB still suspend) or lower `PDF_RENDER_DPI` in the Dockerfile.
- The concurrency limits in `fly.toml` are the only rate limiting. Demo Mode rejects every persistent change before any handler runs, so there is nothing to reset between visitors.
- The admin account in the prepared database is a throwaway. Admins have no bypass in Demo Mode.
