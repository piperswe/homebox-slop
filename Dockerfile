ARG PLAYWRIGHT_VERSION=1.66.1

# Base image with mise. Build stages use Debian (glibc) so the mise-installed
# Go, Node.js, and Rust toolchains run natively.
FROM mirror.gcr.io/library/debian:trixie-slim AS mise
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl git xz-utils \
    && rm -rf /var/lib/apt/lists/*
RUN curl -fsSL https://mise.run | MISE_VERSION=2026.12.3 MISE_INSTALL_PATH=/usr/local/bin/mise sh
ENV PATH="/root/.local/share/mise/shims:${PATH}"
ENV MISE_TRUSTED_CONFIG_PATHS="/app:/src:/go/src/app"

# Node.js base stage
FROM mise AS node-base
WORKDIR /app
COPY mise.toml mise.lock ./
RUN mise install --locked node pnpm

# Node dependencies stage
FROM node-base AS frontend-dependencies

# Copy package.json and lockfile to leverage caching
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile

# Build the label printing WASM the frontend imports. The output is the same
# on every architecture, so build it natively.
FROM --platform=$BUILDPLATFORM mise AS ptouch-wasm-builder
RUN apt-get update \
    && apt-get install -y --no-install-recommends build-essential \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src/ptouch-wasm
COPY mise.toml mise.lock ./
RUN mise install --locked rust
COPY ptouch-wasm .
RUN ./build.sh

# Build Nuxt (frontend) stage
FROM node-base AS frontend-builder
WORKDIR /app

# Copy over source files and node_modules from dependencies stage
COPY frontend . 
COPY --from=frontend-dependencies /app/node_modules ./node_modules
COPY --from=ptouch-wasm-builder /src/frontend/lib/ptouch/pkg ./lib/ptouch/pkg
RUN pnpm build

# Build MCP Apps single-file HTML bundles
FROM node-base AS mcp-apps-builder
WORKDIR /src/mcp-apps
COPY mise.toml mise.lock ./
COPY mcp-apps/package.json mcp-apps/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY mcp-apps .
RUN pnpm build

# Go base stage
FROM mise AS go-base
ENV GOPATH=/go
WORKDIR /go/src/app
COPY mise.toml mise.lock ./
RUN mise install --locked go && mkdir -p /go/bin

# Go dependencies stage
FROM go-base AS builder-dependencies

# Copy go.mod and go.sum for better caching
COPY ./backend/go.mod ./backend/go.sum ./
RUN go mod download

# Build API stage
FROM go-base AS builder
ARG TARGETOS
ARG TARGETARCH
ARG BUILD_TIME
ARG COMMIT
ARG VERSION

# Install necessary build tools
RUN apt-get update && \
    apt-get install -y --no-install-recommends git build-essential gcc g++ && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /go/src/app

# Copy Go modules (from dependencies stage) and source code
COPY --from=builder-dependencies /go/pkg/mod /go/pkg/mod
COPY ./backend .

# Clear old public files and copy new ones from frontend build
RUN rm -rf ./app/api/public
COPY --from=frontend-builder /app/.output/public ./app/api/static/public
COPY --from=mcp-apps-builder /src/backend/internal/mcp/apps/dist/*.html ./internal/mcp/apps/dist/

# Use cache for Go build artifacts
RUN --mount=type=cache,target=/root/.cache/go-build \
    if [ "$TARGETARCH" = "arm" ] || [ "$TARGETARCH" = "riscv64" ];  \
    then echo "nodynamic" $TARGETOS $TARGETARCH; CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
        -ldflags "-s -w -X main.commit=$COMMIT -X main.buildTime=$BUILD_TIME -X main.version=$VERSION" \
        -tags nodynamic -o /go/bin/api -v ./app/api/*.go; \
    else \
         echo $TARGETOS $TARGETARCH; CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
        -ldflags "-s -w -X main.commit=$COMMIT -X main.buildTime=$BUILD_TIME -X main.version=$VERSION" \
        -o /go/bin/api -v ./app/api/*.go; \
    fi

# E2E stage. Keep production last so it remains the default target.
FROM mcr.microsoft.com/playwright:v${PLAYWRIGHT_VERSION}-noble AS playwright
ARG PLAYWRIGHT_VERSION
WORKDIR /app/frontend

RUN apt-get update \
    && apt-get install -y --no-install-recommends poppler-utils \
    && rm -rf /var/lib/apt/lists/*

# Read the versions from the frozen frontend install and ship only the E2E dependencies.
RUN --mount=from=frontend-dependencies,source=/app/node_modules,target=/locked-deps \
    test "$(node -p "require('/locked-deps/@playwright/test/package.json').version")" = "$PLAYWRIGHT_VERSION" \
    && zxing_version=$(node -p "require('/locked-deps/zxing-wasm/package.json').version") \
    && npm install --no-save --package-lock=false --ignore-scripts --no-audit --no-fund \
        "@playwright/test@$PLAYWRIGHT_VERSION" "zxing-wasm@$zxing_version"

COPY --from=builder /go/bin/api /app/homebox
COPY frontend/package.json ./
COPY frontend/lib/api/types/data-contracts.ts ./lib/api/types/
COPY frontend/public/no-image.jpg ./public/
COPY frontend/test ./test

ENV E2E_API_BINARY=/app/homebox \
    HBOX_LOG_LEVEL=debug \
    HBOX_OPTIONS_ALLOW_REGISTRATION=true
ENTRYPOINT ["sh", "./test/run-playwright.sh"]

# Production stage
FROM mirror.gcr.io/library/alpine:latest
ENV HBOX_MODE=production
ENV HBOX_STORAGE_CONN_STRING=file:///?no_tmp_dir=true
ENV HBOX_STORAGE_PREFIX_PATH=data
ENV HBOX_DATABASE_SQLITE_PATH=/data/homebox.db?_pragma=busy_timeout=2000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite

# Install necessary runtime dependencies
RUN apk --no-cache add ca-certificates wget mosquitto-clients poppler-utils && \
    if [ "$TARGETARCH" != "arm" ] || [ "$TARGETARCH" != "riscv64" ]; then apk --no-cache add libwebp libavif libheif libjxl; fi

# Create application directory and copy over built Go binary
RUN mkdir /app
COPY --from=builder /go/bin/api /app
RUN chmod +x /app/api

# Labels and configuration for the final image
LABEL Name=homebox Version=0.0.1
LABEL org.opencontainers.image.source="https://github.com/sysadminsmedia/homebox"

# Expose necessary ports for Homebox
EXPOSE 7745
WORKDIR /app

# Healthcheck configuration
# Shell logic normalizes HBOX_WEB_APP_BASE to always have leading+trailing
# slash (e.g. "homebox" -> "/homebox/") to match Go's normalizePath().
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD sh -c 'B="${HBOX_WEB_APP_BASE:-/}"; B="/${B#/}"; B="${B%/}/"; wget --no-verbose --tries=1 -O - "http://localhost:7745${B}api/v1/status"'

# Persist volume
VOLUME [ "/data" ]

# Entrypoint and CMD
ENTRYPOINT [ "/app/api" ]
CMD [ "/data/config.yml" ]
