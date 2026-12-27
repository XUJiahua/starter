# Agent-native Enterprise Starter

A Go/Gin/GORM service and Vue 3/Element Plus application for projects, work orders,
customers and private attachments. Accounts, tenants, memberships, roles and assignments
are managed online. Password and OIDC sessions use the same local permissions.

## Run locally

From the repository root, use a local Docker Engine or Docker Desktop on a native
ARM64 or AMD64 host. The first build downloads the pinned images and dependencies.

```bash
bash scripts/dev-linux.sh
```

1. Enter a temporary password of 12–72 UTF-8 bytes. Open [the local app](http://127.0.0.1:28187/)
   and sign in as `firstuser`. Change the password and sign in again.
2. In the platform space, create a tenant and select its first owner. Select your own
   account to try the business pages. Platform administrators have no implicit tenant access.
3. Switch to the tenant in the header and open Projects. Changes under `web/src` reload
   live. Ctrl+C removes the disposable SQLite database and network.

Use `STARTER_WEB_PORT=28189 bash scripts/dev-linux.sh` to change ports, or
`bash scripts/dev-linux.sh --check` to check startup and login without an interactive session.
The [two-terminal setup](README.md#本地启动) uses Go 1.27.2+, Node 24, pnpm 10.34.8
and Python 3. Version sources include [go.mod](server/go.mod) and [package.json](web/package.json).

## Deployment and verification

[Production](docs/starter/production-delivery.md) uses the embedded Vue build in
`starterd` and PostgreSQL. Run migrations and the first administrator initialization
offline with `starterctl`. Use a separate, restricted database role for HTTP traffic.

The optional [edge tunnel](docs/starter/tunnel.md) starts disabled. Local development
supports management only. Public access requires wildcard DNS and TLS on a separate
registrable domain, platform verification and an outbound `starteredge` connection.
Target applications retain their own authentication.

Start with `bash scripts/verify.sh --plan`. See the [verification matrix](docs/starter/operations.md#验证时机)
for local checks and the [CI guide](docs/starter/ci-throughput.md) for merge requirements.
The [documentation index](docs/starter/README.md) links to the maintained Chinese guides.

Licensed under [Apache License 2.0](LICENSE).
