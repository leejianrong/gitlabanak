.DEFAULT_GOAL := help

BIN := bin
IMAGE ?= gitlabanak:dev
GOPKGDIRS = $(shell go list -f '{{.Dir}}' ./...)

.PHONY: help web build-ui unitcheck fmtcheck vet lint tidycheck test build smoke demo image imagecheck runnercheck conformance consumer xbuild vulncheck check ci hooks

help: ## list targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

fmtcheck: ## fail on any file gofmt would change
	@dirs="$(GOPKGDIRS)"; [ -n "$$dirs" ] || { echo "go list returned no packages"; exit 1; }; \
	out=$$(gofmt -l $$dirs); [ -z "$$out" ] || { echo "gofmt needed:"; echo "$$out"; exit 1; }

vet: ## go vet
	go vet ./...

lint: export GOLANGCI_LINT_CACHE := $(CURDIR)/$(BIN)/golangci-lint-cache
lint: ## golangci-lint
	golangci-lint run ./...

tidycheck: ## fail if go.mod or go.sum are not tidy
	go mod tidy -diff

test: ## unit tests with the race detector, no cache
	go test -race -count=1 ./...

build: ## build the binary into bin/
	CGO_ENABLED=0 go build -o $(BIN)/gitlabanak ./cmd/gitlabanak

smoke: build ## run the real binary on a free port and check the basics
	tools/smoke.sh
	tools/smoke-service.sh

demo: build ## run python-gitlab against the binary twice and compare (needs uv)
	tools/demo.sh

image: ## build the container image
	docker build -t $(IMAGE) .

conformance: build ## run the conformance suite against the binary (IMAGE=... for the container)
	tools/conformance.sh

consumer: build ## run the consumer example against the binary (IMAGE=... for the container)
	SUITE=examples/consumer tools/conformance.sh

runnercheck: image ## register the real gitlab-runner against the image and see it poll (needs docker)
	tools/runnercheck.sh $(IMAGE)
	MODE=service tools/runnercheck.sh $(IMAGE)

imagecheck: image ## check image size, user and start time
	tools/imagecheck.sh $(IMAGE)

xbuild: ## cross-compile linux amd64 and arm64
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/gitlabanak
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/gitlabanak

vulncheck: ## govulncheck (fails only on vulnerabilities our code can reach)
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

web: ## build the UI: install from the lockfile without scripts, check, test, build, audit, size budget (needs Node)
	cd web && npm ci --ignore-scripts && npm run check && npm test && npm run build && npm audit --audit-level=high
	tools/webbudget.sh web/dist
	tools/webcsp.sh web/dist

build-ui: web ## the binary with the UI embedded
	go build -tags ui -o bin/gitlabanak ./cmd/gitlabanak

unitcheck: ## systemd-analyze verify on the example unit (skipped where systemd is missing)
	@command -v systemd-analyze >/dev/null || { echo "unitcheck: systemd-analyze not found, skipped"; exit 0; }; \
	mkdir -p bin; \
	sed 's|/usr/local/bin/gitlabanak|/usr/bin/true|; s|^User=.*|User=root|; s|^Group=.*|Group=root|' examples/deploy/gitlabanak.service >bin/unitcheck.service; \
	out=$$(systemd-analyze verify bin/unitcheck.service 2>&1 | grep unitcheck.service); [ -z "$$out" ] || { echo "$$out"; exit 1; } # verify exits 0 on a parse error, and warns about the host's own units

check: fmtcheck vet lint tidycheck unitcheck ## fast static gates

ci: check test xbuild ## everything CI runs

hooks: ## install the pre-push hook
	printf '#!/bin/sh\nexec make check test\n' > .git/hooks/pre-push
	chmod +x .git/hooks/pre-push
