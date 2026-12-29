SHELL = /bin/bash

#SCRIPT_DIR         = $(shell pwd)/etc/script
# Canonical Starter artifacts: embedded Vue dist + starterd/starterctl.
IMAGE_NAME          ?= starter
TAGS_OPT            ?= review
STARTER_RELEASE_DIR ?= $(CURDIR)/starter-release

.PHONY: build image images build-web-local build-local build-image-starter

build:
	cd web && corepack pnpm install --frozen-lockfile
	STARTER_RELEASE_DIR="$(STARTER_RELEASE_DIR)" bash scripts/build-starter-release.sh

# Development-only frontend compilation. Production always embeds dist in starterd.
build-web-local:
	cd web && corepack pnpm install --frozen-lockfile && corepack pnpm run build

build-local: build

build-image-starter: build
	docker build -t ${IMAGE_NAME}:${TAGS_OPT} "$(STARTER_RELEASE_DIR)"

image: build-image-starter
images: build-image-starter

.PHONY: preview
preview:
	node scripts/preview.mjs $(ARGS)

# No registry or release credentials are needed for any local target.
.PHONY: release-check release-snapshot release-images release-verify release-dry-run
release-check:
	goreleaser check -f .goreleaser.yaml
	goreleaser check -f .goreleaser.publish.yaml
	node --test scripts/release.test.mjs

release-snapshot release-images: release-check
	bash scripts/release/package.sh

release-verify:
	node scripts/verify-artifact.mjs --production --source "$$(git rev-parse HEAD)" "$$(realpath "$(STARTER_RELEASE_DIR)")/manifest.json"

release-dry-run: release-check
	bash scripts/release/package.sh 0.0.0-rc.0 --smoke
