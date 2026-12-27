# Agent-native Enterprise Starter

The maintained setup and delivery guide is [README.md](README.md). This project uses
Go/Gin/GORM and Vue 3/Element Plus, with online account, tenant, member, role and
assignment management. Only the first administrator of an empty identity store is
initialized offline; migrations and module generation remain explicit offline steps.
The current toolchain requires Go 1.27.2+, Node 24 and pnpm 10.34.8; the version
sources are `server/go.mod` and `web/package.json`.

The optional [edge tunnel](docs/starter/tunnel.md) uses wildcard DNS and TLS on a
separate registrable domain. Platform administrators verify and enable the
ingress online. Tenant applications receive individual hostnames on creation.

Licensed under [Apache License 2.0](LICENSE).
