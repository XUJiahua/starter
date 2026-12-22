# 演示环境：生产构建的 Vue 嵌入 Go 二进制，使用临时 SQLite，不含 DevTools 和热更新。
FROM node:24-bookworm AS build
ARG GO_VERSION=1.27.2
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture).tar.gz" | tar -C /usr/local -xz
ENV PATH="/usr/local/go/bin:${PATH}" GOTOOLCHAIN=local CGO_ENABLED=0
RUN corepack enable
WORKDIR /app
COPY . .
RUN cd web && corepack pnpm install --frozen-lockfile \
 && VITE_STARTER_ENTRY=1 VITE_BASE_API=/api VITE_FILE_API=/api corepack pnpm run build
RUN cd server/internal/starter/webui/assets && find . -mindepth 1 ! -name README.txt -delete \
 && cp -r /app/web/dist/. . \
 && cd /app/server \
 && go build -trimpath -o /out/starterctl ./cmd/starterctl \
 && go build -trimpath -o /out/starterd ./cmd/starterd

FROM node:24-bookworm-slim
COPY --from=build /out/ /usr/local/bin/
COPY .loopool/preview/start.sh /usr/local/bin/start.sh
RUN chmod +x /usr/local/bin/start.sh && useradd -m starter
USER starter
CMD ["start.sh"]
