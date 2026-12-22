## Tool Binaries
LOCALBIN ?= $(shell pwd)/.bin
GOLANGCI_LINT ?= $(LOCALBIN)/golangci-lint
PKGSITE ?= $(LOCALBIN)/pkgsite

## Tool Versions
GOLANGCI_LINT_VERSION ?= v2.15.0
PKGSITE_VERSION ?= v0.1.0

## Docs server
DOCS_PORT ?= 8089

GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS ?= -X main.commit=$(GIT_COMMIT) -X main.date=$(BUILD_DATE)

.PHONY: test build clean install tidy

test:
	go test -v ./...

# Run OpenAPI integration tests (builds binary, starts server)
test\:openapi: build
	CLICKY_OPENAPI_TEST_BINARY="$(CURDIR)/clicky" go test -count=1 -v -tags integration -timeout 60s ./rpc/ -run TestOpenAPIServe_E2E

# Run tests with coverage
test-coverage:
	go test -v -cover ./...

# Build the binary
build:
	go build -ldflags "$(LDFLAGS)" -o clicky ./cmd/clicky/

# Packages a browser-side (GOOS=js) build of a clicky consumer links, e.g. a
# model package whose Pretty() returns api.Text. Keep them free of terminal-only
# dependencies (bubbletea, clipboard, SIGWINCH).
WASM_PACKAGES ?= ./api ./api/icons ./api/tailwind

# wasm-check compiles the browser-safe packages for js/wasm and asserts (via
# api/wasmtest's native deps test) that none of them reaches a heavy module.
.PHONY: wasm-check
wasm-check:
	GOOS=js GOARCH=wasm go build -o /dev/null $(WASM_PACKAGES)
	go test -count=1 -run TestBrowserBuildOfAPIAvoidsForbiddenModules ./api/wasmtest/

# test-wasm runs the wasm-tagged renderers under node. env -i: wasm_exec.js
# refuses to start when the command line plus environment exceeds its limit.
.PHONY: test-wasm
test-wasm:
	env -i PATH="$(PATH)" HOME="$(HOME)" GOOS=js GOARCH=wasm \
		go test -count=1 -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./api/wasmtest/

# Serve Go package documentation locally and open a browser.
# Override the port with `make docs DOCS_PORT=9000` if it is in use.
# pkgsite is installed to $(LOCALBIN) (pinned + cached) and run directly, so it
# starts fast and shuts down cleanly on Ctrl-C instead of orphaning the port.
.PHONY: docs
docs: pkgsite
	$(PKGSITE) -http=:$(DOCS_PORT) -open .

.PHONY: pkgsite
pkgsite: $(PKGSITE) ## Download pkgsite locally if necessary.
$(PKGSITE): $(LOCALBIN)
	test -s $(PKGSITE) || GOBIN=$(LOCALBIN) go install golang.org/x/pkgsite/cmd/pkgsite@$(PKGSITE_VERSION)

# Astro/Starlight guide site under docs/site (entities, filters, lookups, actions).
# Node 24 and Chrome are required to render the Facet diagrams.
.PHONY: docs-site docs-site-build
docs-site:
	cd docs/site && pnpm install --frozen-lockfile && pnpm dev

docs-site-build:
	cd docs/site && pnpm install --frozen-lockfile && pnpm build

.PHONY: docs-site-diagrams
docs-site-diagrams:
	pnpm --dir docs/site install --frozen-lockfile
	pnpm --dir docs/site run render:diagrams

# Terminal recordings embedded in the landing page. Each .exp drives a real
# example command; asciinema records it at the size the player renders.
.PHONY: docs-site-casts
docs-site-casts:
	asciinema rec --headless --overwrite --window-size 84x16 --idle-time-limit 1.5 \
		--command "expect docs/site/casts/stack-restart-i.exp" docs/site/public/casts/stack-restart-i.cast

# Clean build artifacts
clean:
	rm -f clicky
	go clean

# Install dependencies
install: build
	mv clicky /usr/local/bin/clicky

# Run linter
.PHONY: lint lint-clicky-ui
lint: golangci-lint
	$(GOLANGCI_LINT) run ./...
	go vet ./...

lint-clicky-ui:
	cd examples/enitity/webapp && pnpm install --frozen-lockfile && pnpm run lint:clicky-ui

.PHONY: golangci-lint
golangci-lint: $(LOCALBIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)/golangci-lint ## Download the pinned golangci-lint locally if necessary.
	ln -sf $(abspath $<) $(GOLANGCI_LINT)
$(LOCALBIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)/golangci-lint:
	curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $(dir $@) $(GOLANGCI_LINT_VERSION)


# Go module directories (each has its own go.mod)
GO_MODULES := . aichat cache/swr telltale valkey examples examples/enitity examples/uber_demo

# Run go mod tidy in every module
.PHONY: tidy
tidy:
	@for dir in $(GO_MODULES); do \
		echo "go mod tidy: $$dir"; \
		(cd $$dir && go mod tidy) || exit 1; \
	done

# Format code and tidy all modules
.PHONY: fmt
fmt: tidy
	gofmt -s -w .

# Run all checks
check: fmt lint test

# Run goreleaser in snapshot mode (local testing)
release-snapshot:
	goreleaser release --snapshot --clean

# Run goreleaser check
release-check:
	goreleaser check

# Build Docker image locally
docker-build:
	docker build -t clicky:latest .

# Run Docker container
docker-run:
	docker run --rm clicky:latest --help


# Default target
all: install fmt test build

$(LOCALBIN):
	mkdir -p $(LOCALBIN)
