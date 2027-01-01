# Deployment and Maintenance

This page covers operating a Docker deployment after the initial [Getting Started](./getting-started.md) setup.

The image runs one Shisho process that serves both the web interface and API on container port `5173`. It also includes [FFmpeg](https://ffmpeg.org/), which Shisho uses to join an [audiobook of several M4B files](./supported-formats.md#audiobooks-of-several-files) into one download and to [convert audiobooks between MP3 and M4B](./supported-formats.md#conversions), and which [plugins](./plugins/host-api-reference.md#ffmpeg) can use.

## Choose an Image Tag

Published images support Linux AMD64 and ARM64.

- A pinned release tag, such as `ghcr.io/shishobooks/shisho:0.0.49`, keeps deployments reproducible and changes only when you edit the tag.
- `ghcr.io/shishobooks/shisho:latest` follows the newest release and is convenient for evaluation, but a future pull may introduce application and database changes.

Use a pinned tag for installations where you want to review and schedule each update.

## Persistent State

With the default container paths, persist `/config`. It contains:

- The SQLite database at `/config/shisho.db`
- Server caches under `/config/cache`
- Installed plugins and plugin data under `/config/plugins`
- `/config/shisho.yaml`, if you use a config file

Also protect these deployment-specific resources:

- The deployment secret containing `JWT_SECRET`
- Writable media, including Shisho-generated covers and sidecars
- A custom database path if `DATABASE_FILE_PATH` points outside `/config`
- Custom cache, upload, or plugin directories if they point outside `/config`

The image creates `/config` and adjusts its ownership for `PUID` and `PGID`. It does not create or adjust ownership for `/data`, `/media`, or other custom mounts.

## Back Up Shisho

Stop the container before making a filesystem copy of the database. SQLite may use write-ahead logging, so copying only `shisho.db` while Shisho is running can omit committed data from the `-wal` file or capture mismatched files.

For the bind-mount layout from Getting Started:

```bash
docker compose stop shisho
tar -C . -czf "shisho-config-$(date +%Y%m%d-%H%M%S).tar.gz" config
docker compose start shisho
```

Store the archive and the JWT secret securely. If the database, cache, plugin data, or media uses another host path or volume, back it up separately while the container is stopped. Media backups matter because scans and metadata edits can write sidecars and covers, and file organization can move or rename content.

Test backups by restoring them in an isolated environment. An untested archive is not a recovery plan.

## Update Shisho Safely

:::warning[Back Up Before Updating]
Shisho automatically applies forward database migrations during startup. Database downgrades are not guaranteed, so changing the image tag back may not make a database migrated by a newer release compatible with an older release.

Take and test a stopped-container backup before updating. Recovery may require restoring that pre-update backup as well as the corresponding application version.
:::

Users with Config Read permission see **Update available** at the bottom of the sidebar when a newer release is out, linked to the release notes. See [`update_check_enabled`](./configuration.md#application).

1. Read the release notes and choose the target tag. When a release changes something you must act on (a renamed config option, a changed default, a removed route), it is listed under **Breaking Changes** at the top of the release notes and of that version's entry in `CHANGELOG.md`. Effects that need nothing from you but are worth planning around, such as a larger image or a slow first start, are listed under **Notices** right after it.
2. Stop Shisho and take a backup of `/config` and any custom state paths.
3. Update the image tag in `docker-compose.yml`.
4. Pull and recreate the container.
5. Inspect logs, health, and normal library access.

```bash
docker compose stop shisho
# Back up persistent state here.
docker compose pull shisho
docker compose up -d
docker compose logs -f shisho
```

Startup applies migrations before the web frontend is served.

## Restore a Backup

:::warning[Restore a Consistent Backup]
Do not restore only `shisho.db` from a live filesystem copy, and do not use a restore to downgrade a newer database in place. Restore a complete, consistent stopped-container backup and select an application version compatible with it. Keep the current state until the restored installation has been verified.
:::

1. Stop Shisho.
2. Move the current state aside rather than deleting it immediately.
3. Restore the complete `/config` backup, plus any custom database, plugin, cache, media, and secret paths.
4. Select an application version compatible with the restored database.
5. Start Shisho and inspect migration and startup logs.
6. Verify login, libraries, and representative files before removing the previous state.
7. Ask anyone using the [Shisho app](./shisho-app.md#setting-up-a-server-again) to sign out of it and sign in again, so it downloads the restored libraries.

## Health Checks

The image exposes:

```text
GET /health
```

Use it as a liveness signal that the HTTP service is responding. It also answers `HEAD`, for monitors that probe that way:

```bash
curl --fail http://localhost:5173/health
```

The endpoint is not a database readiness or integrity check. It does not replace checking startup logs, confirming migrations completed, logging in, or reading representative library data.

## Logs

Follow container output with:

```bash
docker compose logs -f shisho
```

The image emits JSON logs by default. Set `LOG_FORMAT=console` for human-readable output. **Administration > Logs** shows recent application logs to users with Config Read permission. Container logs remain important for startup failures and reverse proxy issues.

## HTTPS and Reverse Proxies

:::warning[Protect the HTTP Origin]
Shisho trusts forwarded headers from private-network peers. A client that can reach the origin through such a peer can influence generated URLs and secure-cookie handling if the proxy passes through client-supplied headers. Restrict origin access to your trusted proxy and have it overwrite forwarded headers before exposing the service. Keep direct access on a trusted local network if you do not need public access.
:::

Terminate HTTPS at a trusted reverse proxy and proxy to Shisho's container port `5173`. Preserve the original `Host` and supply `X-Forwarded-Proto` for the public scheme. See [Device URLs](#device-urls) if the public address uses a non-default port.

Shisho accepts `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-Port`, `X-Forwarded-Prefix`, and `X-Forwarded-For` only when the direct TCP peer is loopback, link-local, an RFC 1918 IPv4 address, or an IPv6 unique-local address in `fc00::/7`. It strips these headers from public-address peers. Trust depends on the direct connection, not an address claimed in `X-Forwarded-For`. Connect a remote proxy over a private network if its public address would otherwise reach Shisho directly.

Shisho must be served from the origin root, such as `https://books.example.com/`. Deploying it below a path prefix such as `https://example.com/shisho/` is not supported.

The reverse proxy must pass all of these public route families without rewriting them to the frontend:

- `/api/*` for the application API and event streams
- `/opds/*` for OPDS feeds
- `/kobo/*` for Kobo sync
- `/koreader/*` for KOReader's progress sync, the [KOReader plugin](./koreader.md), and [CrossPoint and CrossInk](./crosspoint.md) sync
- `/ereader/*` for the eReader browser
- `/e/*` for short eReader setup URLs
- `/mobile/*` for the [Shisho app](./shisho-app.md)

Do not strip `/api` before forwarding it. Also pass `/health` if your external monitor uses it. The browser interface and API must share an origin; Shisho does not send CORS permission headers for cross-origin browser access.

The proxy must also:

- Pass Shisho's `X-Shisho-*` response headers through unchanged. The KOReader plugin and the Shisho app use them to tell which features a server supports, and open browser tabs use them to notice an update.
- Disable response buffering for event streams under `/api`, so live updates arrive promptly.
- Leave Shisho's own caching headers alone. Do not add a blanket proxy cache rule.

[Uploads](./uploading-books.md) work behind a proxy's default request body limit, such as nginx's 1 MB `client_max_body_size`, because the browser sends smaller pieces until the proxy accepts them. Raising the limit to at least 16 MB, or `0` for no limit in nginx, makes uploads faster.

Review authentication for [OPDS](./opds.md), Kobo, and eReader links before publishing them. Treat device URLs and [Device passwords](./users-and-permissions.md#device-password) as secrets.

### Device URLs

Kobo sync and OPDS send devices absolute URLs for downloads and covers. Shisho builds them from the address the device used:

- **Scheme**: `https` when a trusted proxy sends `X-Forwarded-Proto: https`, otherwise `http`.
- **Host**: `X-Forwarded-Host` from a trusted proxy, otherwise the request's `Host` header.
- **Port**: a port already in that host is kept. Otherwise Shisho adds `X-Forwarded-Port` when a trusted proxy sends it. A request with none of `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-Port`, `X-Forwarded-Prefix`, or `X-Forwarded-For` is treated as direct and gets the port the connection arrived on. Ports `80` and `443` are never added.

Kobo devices leave the port out of `Host`, so this matters most for Kobo sync:

- **Direct access**, such as `http://nas:5173` with no proxy, works when the host port matches Shisho's listening port, as in the default `5173:5173` mapping. URLs carry `:5173`. With a remapped port such as `8080:5173`, Shisho only sees `5173`, so Kobo URLs point at the wrong port. For direct Kobo access on another port, set `SERVER_PORT` to that port and publish it on both sides, such as `SERVER_PORT=8080` with `8080:8080`, or put a proxy in front.
- **Behind a proxy on `443` or `80`** needs nothing extra. Shisho does not add its own container port to proxied requests.
- **Behind a proxy on another public port**, such as `https://books.example.com:8443`, have the proxy send that public port as `X-Forwarded-Port` or include it in `X-Forwarded-Host`. Without either, Kobo downloads and covers point at the default port and fail.

## Outbound Connections

Core local library management does not require sending your library to a hosted Shisho service. The web app's scripts, styles, and fonts all come from your Shisho server, so browsers can load it on a network without internet access. By default, Shisho asks GitHub whether a newer release is out; [`update_check_enabled`](./configuration.md#application) describes when it asks and what it sends, and turns it off. Features you explicitly use can also make outbound connections, including plugin repository access, plugin installation and updates, metadata or cover providers configured through plugins, Audible chapter lookup, and Kobo integration. Plugins can implement their own network behavior, so review a plugin and its configuration before enabling it.

## Maintain Server Caches

Generated downloads, cover thumbnails, extracted CBZ pages, and rendered PDF pages live under `CACHE_DIR`, which defaults to `/config/cache`. Each of these four caches has its own size limit under **Administration > Cache**.

Cover thumbnails are generated when a cover is first shown at a size, not by scans, so the first view of an uncached cover can take longer.

To change a limit, set **Maximum size (GiB)** on the cache's card under **Administration > Cache**, then select **Save limit**. Fractional values are allowed, from 0 to 1024 GiB. Select **No limit** instead to let the cache use as much disk space as it needs. A saved limit applies immediately. Lowering a limit removes the least recently used files until the cache fits.

| Cache | Default limit | Over the limit |
|-------|---------------|----------------|
| **Cover Thumbnails** | 1 GiB | The least recently used thumbnails are removed. `0` keeps no thumbnails on disk, so every uncached request resizes the cover again. |
| **Downloads** | 5 GiB | The least recently used downloads are removed after each new one. The cache can go over its limit while a bulk download is running. |
| **CBZ Pages** and **PDF Pages** | No limit | The least recently used pages are removed. The cache can briefly go over its limit while recently opened pages finish loading. |

:::warning[Check the Cache Before Clearing]
Clearing a cache permanently deletes its generated files, but does not delete the library database, source media, or original covers. Verify that you selected the intended cache. The content can be regenerated, although the next affected cover, download, or reader request may be slower.
:::

Users with Config Read permission can open **Administration > Cache** to inspect each cache. Config Write permission is required to change a limit or select **Clear**. See [Configuration](./configuration.md#cache) for the cache directory and PDF rendering options.
