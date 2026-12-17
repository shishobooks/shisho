# syntax=docker/dockerfile:1

# Build tools run natively; only the runtime image uses the target platform.
# =============================================================================
# Stage 1: Generate TypeScript Types
# =============================================================================
FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine AS typegen

WORKDIR /app

# Install tygo (pinned to same version as mise.toml)
RUN go install github.com/gzuidhof/tygo@v0.2.20

# Copy Go modules for type generation
COPY go.mod go.sum ./
RUN go mod download

# Copy source files and config needed for type generation
COPY tygo.yaml ./
COPY pkg/ ./pkg/
COPY koreader-plugin/ ./koreader-plugin/

# Generate TypeScript types
RUN tygo generate

# =============================================================================
# Stage 2: Build Frontend
# =============================================================================
FROM --platform=$BUILDPLATFORM node:24.21.0-alpine AS frontend-builder

WORKDIR /app

# Install pnpm via corepack (reads version from packageManager field in package.json)
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY packages/plugin-sdk/package.json ./packages/plugin-sdk/
RUN corepack enable && corepack install

# Install production dependencies only (build tools, not test/lint tools)
# Note: fetch-timeout for slow registry requests is configured in .npmrc
RUN pnpm install --prod --frozen-lockfile

# Copy frontend source
COPY app/ ./app/
COPY public/ ./public/
COPY index.html tsconfig.json tsconfig.app.json tsconfig.node.json vite.config.ts components.json ./

# Copy generated TypeScript types from typegen stage
COPY --from=typegen /app/app/types/generated/ ./app/types/generated/

# Build frontend
RUN NODE_ENV=production pnpm build

# =============================================================================
# Stage 3: Build Backend
# =============================================================================
FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine AS backend-builder

WORKDIR /app

# Install dependencies first (better layer caching)
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build
COPY cmd/ ./cmd/
COPY pkg/ ./pkg/
COPY koreader-plugin/ ./koreader-plugin/
COPY internal/ ./internal/
COPY --from=frontend-builder /app/build/app/ ./pkg/frontend/dist/

# Keep target and version arguments after dependency installation for caching.
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev

# Cross-compile a static binary with the embedded frontend and version.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /app/shisho -installsuffix cgo \
    -ldflags "-w -s -X github.com/shishobooks/shisho/pkg/version.Version=${VERSION}" \
    ./cmd/api

# =============================================================================
# Stage 4: Final Production Image
# =============================================================================
FROM alpine:3.23

# Install certificates for outbound HTTPS, su-exec for dropping privileges,
# and ffmpeg, which the server runs to join an M4B's Tracks and plugins run
# through shisho.ffmpeg (ADR 0036).
RUN apk add --no-cache ca-certificates su-exec ffmpeg

# ffmpeg and its libraries are GPL and LGPL, so the image carries a notice
# naming every installed package's license and where Alpine publishes its
# source. The list is generated, so it follows Alpine's package updates.
COPY <<'EOF' /usr/share/licenses/NOTICE
This image runs Shisho (https://github.com/shishobooks/shisho), which is
MIT-licensed, on Alpine Linux. Shisho runs FFmpeg as a separate program and
does not link it.

Every package below is installed unmodified from Alpine Linux's
repositories. Each line gives the package and version, its architecture,
the Alpine package it is built from in braces, and its license as SPDX
identifiers in parentheses. FFmpeg is licensed GPL-2.0-or-later AND
LGPL-2.1-or-later, and LAME (lame-libs) LGPL-2.0-or-later.

- License texts: https://spdx.org/licenses/
- Build recipes, by the package in braces, under main/ or community/:
  https://gitlab.alpinelinux.org/alpine/aports/-/tree/@BRANCH@-stable
- Source archives: https://distfiles.alpinelinux.org/distfiles/v@BRANCH@/

EOF
RUN branch=$(cut -d . -f 1,2 /etc/alpine-release) && \
    sed -i "s/@BRANCH@/$branch/g" /usr/share/licenses/NOTICE && \
    apk list --installed | sort >> /usr/share/licenses/NOTICE

# Create default non-root user
RUN addgroup -g 1000 shisho && \
    adduser -u 1000 -G shisho -s /bin/sh -D shisho

# Create necessary directories
RUN mkdir -p /config && \
    chown -R shisho:shisho /config

WORKDIR /app

# Copy the binary with its embedded frontend and the entrypoint
COPY --from=backend-builder /app/shisho /app/shisho
COPY scripts/docker-entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/entrypoint.sh

# Set environment variables
ENV LOG_FORMAT=json
ENV SERVER_PORT=5173

# Default UID/GID (can be overridden with environment variables)
ENV PUID=1000
ENV PGID=1000

# Expose HTTP port
EXPOSE 5173

# Health check (start-period allows time for initial migrations on slow storage).
# Shell form, so an overridden SERVER_PORT is read at runtime.
HEALTHCHECK --interval=30s --timeout=3s --start-period=120s --retries=3 \
    CMD wget -q --spider "http://localhost:${SERVER_PORT}/health" || exit 1

ENTRYPOINT ["/app/entrypoint.sh"]
