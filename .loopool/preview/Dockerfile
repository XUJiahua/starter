# The launcher selects the native child of each pinned public image.
# Index defaults keep direct native Docker builds on the same versions.
ARG GO_DIGEST=sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61
ARG NODE_DIGEST=sha256:94e2ee3f505eff24c7ce2b866a6df9285f9652c42c9beefd1070ec3effc13e1f
FROM golang@${GO_DIGEST} AS server
ARG BUILDPLATFORM
ARG TARGETPLATFORM
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src/server
RUN test "$BUILDPLATFORM" = "$TARGETPLATFORM" && test "linux/$(go env GOHOSTARCH)" = "$TARGETPLATFORM"
COPY server/go.mod server/go.sum ./
COPY server/third_party/remotedialer ./third_party/remotedialer
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY server/ ./

FROM server AS backend
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -buildvcs=false -o /out/ ./cmd/starterctl ./cmd/starterdev

FROM node@${NODE_DIGEST} AS frontend
ARG BUILDPLATFORM
ARG TARGETPLATFORM
RUN test "$BUILDPLATFORM" = "$TARGETPLATFORM" && test "linux/$(dpkg --print-architecture)" = "$TARGETPLATFORM" \
 && corepack enable && mkdir -p /app/web && chown node:node /app/web
USER node
WORKDIR /app/web
COPY --chown=node:node web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN corepack pnpm install --frozen-lockfile
ENV COREPACK_ENABLE_NETWORK=0
COPY --chown=node:node web/ ./
COPY scripts/runtime-env/vite-diagnostics.mjs /app/scripts/runtime-env/
# Native loopback starterdev and Vite. Only web/src is mounted for hot reload.
FROM frontend AS development
COPY --from=backend /out/ /usr/local/bin/
COPY deploy/starter/dev-start.sh /usr/local/bin/starter-dev
ENTRYPOINT ["bash","/usr/local/bin/starter-dev"]

# The preview platform still receives an embedded UI and disposable SQLite.
FROM frontend AS assets
RUN VITE_STARTER_ENTRY=1 VITE_BASE_API=/api VITE_FILE_API=/api corepack pnpm run build

FROM server AS embedded
COPY --from=assets /app/web/dist/ ./internal/starter/webui/assets/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -buildvcs=false -o /out/ ./cmd/starterctl ./cmd/starterd

FROM node@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS demo
COPY --from=embedded /out/ /usr/local/bin/
COPY .loopool/preview/start.sh /usr/local/bin/start.sh
RUN chmod +x /usr/local/bin/start.sh && useradd -m starter
USER starter
CMD ["start.sh"]
