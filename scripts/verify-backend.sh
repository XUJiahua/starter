#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../server"
node --test ../scripts/check-retired-identifiers.test.mjs
files=$(gofmt -l internal/starter config cmd)
if [[ -n "$files" ]]; then
  echo "Run gofmt on:"
  echo "$files"
  exit 1
fi
if [[ "${1:-}" == --format-only && $# == 1 ]]; then exit 0; fi
if [[ $# != 0 ]]; then echo 'usage: verify-backend.sh [--format-only]' >&2; exit 2; fi
go vet ./...
# This is the per-package suite envelope, not a runtime request deadline.
go test -race -count=1 -timeout=15m ./...
# The real fixture entry is build-tagged; keep its connection-recycling and
# transactional foreign-key assertions in the same required backend gate.
go test -race -count=1 -tags=starter_e2e ./internal/starter/e2e
go build ./...
