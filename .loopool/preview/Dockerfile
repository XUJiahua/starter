FROM node:24-bookworm
ARG GO_VERSION=1.27.2
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture).tar.gz" | tar -C /usr/local -xz
ENV PATH="/usr/local/go/bin:${PATH}" GOTOOLCHAIN=local
RUN corepack enable
WORKDIR /app
COPY . .
RUN cd web && corepack pnpm install --frozen-lockfile
RUN cd server && go build -o /usr/local/bin/starterctl ./cmd/starterctl && go build -o /usr/local/bin/starterdev ./cmd/starterdev
RUN chmod +x .loopool/preview/start.sh
CMD [".loopool/preview/start.sh"]
