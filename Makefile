# Dev tasks only. Users run the sona binary itself: sona tui | web | list | export | ci | version.
# Tailwind targets (css, dev-css) get added with the MR that introduces Tailwind.

ifeq ($(OS),Windows_NT)
EXE := .exe
endif
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.DEFAULT_GOAL := help
.PHONY: help test vet build tui generate check-generated dev-web release clean

help: ## list targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'

test: ## run unit tests
	go test ./...

vet: ## go vet
	go vet ./...

build: ## build sona for this machine into bin/
	go build -ldflags "$(LDFLAGS)" -o bin/sona$(EXE) .

tui: ## run the TUI from source (needs SONAR_HOST_URL, SONAR_TOKEN)
	go run . tui

generate: ## regenerate *_templ.go from the .templ views (commit the result)
	go tool templ generate

check-generated: generate ## fail if the committed *_templ.go are stale (for CI)
	git diff --exit-code -- '*_templ.go'

dev-web: ## live reload: rebuild on .templ/.go changes, browse http://localhost:7331
	go tool templ generate --watch --proxy=http://127.0.0.1:8080 --cmd="go run . web"

release: test ## cross-compile sona for Windows, macOS and Linux into dist/
	@rm -rf dist && mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=dist/sona-$(VERSION)-$$os-$$arch$$ext; echo $$out; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$out . || exit 1; \
	done
	@cd dist && sha256sum sona-* > SHA256SUMS

clean: ## remove build output
	rm -rf bin dist
