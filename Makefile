# Dev tasks only. Users run the sona binary itself: sona tui | web | list | export | ci | version.

ifeq ($(OS),Windows_NT)
EXE := .exe
endif
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

# Tailwind CSS standalone CLI, pinned: the committed app.css must rebuild byte for byte.
# Use one on PATH (winget install --id TailwindLabs.TailwindCSS --version 4.3.5 --exact)
# or `make tailwind` to download it into bin/ (Linux, macOS, CI; glibc or musl).
# The recipes need a POSIX sh (Git Bash on Windows).
TAILWIND_VERSION := 4.3.5
TAILWIND ?= $(shell command -v tailwindcss 2>/dev/null || echo bin/tailwindcss$(EXE))
CSS_IN  := internal/web/input.css
CSS_OUT := internal/web/static/app.css

.DEFAULT_GOAL := help
.PHONY: help test vet build tui generate tailwind css check-generated dev dev-web dev-css release clean

help: ## list targets
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "%-16s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

test: ## run unit tests
	go test ./...

vet: ## go vet
	go vet ./...

build: ## build sona for this machine into bin/
	go build -ldflags "$(LDFLAGS)" -o bin/sona$(EXE) ./cmd/sona

tui: ## run the TUI from source (needs SONAR_HOST_URL, SONAR_TOKEN)
	go run ./cmd/sona tui

generate: ## regenerate *_templ.go from the .templ views (commit the result)
	go tool templ generate

tailwind: ## download Tailwind CSS $(TAILWIND_VERSION) into bin/ and check its sha256 (CI, Linux, macOS; Windows: winget)
	@set -e; out=bin/tailwindcss; \
	if [ -x $$out ] && $$out --help 2>&1 | grep -q 'v$(TAILWIND_VERSION)'; then echo "$$out: tailwindcss v$(TAILWIND_VERSION) already there"; exit 0; fi; \
	libc=; ls /lib/ld-musl-* >/dev/null 2>&1 && libc=-musl; \
	case "$$(uname -s)-$$(uname -m)$$libc" in \
	  Linux-x86_64)        a=tailwindcss-linux-x64;        h=e47695cee3f0d90623a91f3939b08bdee610eb5ad99340adff9d4145b284d6cc;; \
	  Linux-aarch64)       a=tailwindcss-linux-arm64;      h=ffcd0d21dbd7c605dc12743ff0c0b47debc963c86b399674084c1c8f2c96ecad;; \
	  Linux-x86_64-musl)   a=tailwindcss-linux-x64-musl;   h=bb050edd13f15006d872a9bb1772b908618a8df6806d30bf095cba26a09e640b;; \
	  Linux-aarch64-musl)  a=tailwindcss-linux-arm64-musl; h=564dad3028c029b0c69042c66a7a79873ed7289b73fcb7b37973fbf79cb9a32f;; \
	  Darwin-arm64)        a=tailwindcss-macos-arm64;      h=f3f4f5d1727e2b693b8f1c9a1492b5dd87008c86ea286bee1589cb458e6235fc;; \
	  Darwin-x86_64)       a=tailwindcss-macos-x64;        h=a63702686a3ed048b3135d84a73be49ea9d47f880c9b20e54b3ef60934ad8cdf;; \
	  MINGW*|MSYS*|CYGWIN*) echo "on Windows: winget install --id TailwindLabs.TailwindCSS --version $(TAILWIND_VERSION) --exact"; exit 1;; \
	  *) echo "no pinned Tailwind binary for $$(uname -sm)$$libc"; exit 1;; \
	esac; \
	mkdir -p bin; trap 'rm -f $$out.part' EXIT; \
	curl -fsSL -o $$out.part https://github.com/tailwindlabs/tailwindcss/releases/download/v$(TAILWIND_VERSION)/$$a; \
	got=$$( (sha256sum $$out.part 2>/dev/null || shasum -a 256 $$out.part) | cut -d' ' -f1); \
	if [ "$$got" != "$$h" ]; then echo "sha256 mismatch for $$a"; exit 1; fi; \
	chmod +x $$out.part; mv $$out.part $$out; echo "$$out: tailwindcss v$(TAILWIND_VERSION), sha256 ok"

TAILWIND_BUILD = "$(TAILWIND)" -i $(CSS_IN) -o $(CSS_OUT) --minify

css: ## build internal/web/static/app.css with Tailwind (commit the result)
	@"$(TAILWIND)" --help 2>&1 | grep -q 'v$(TAILWIND_VERSION)' || { echo "need tailwindcss v$(TAILWIND_VERSION) (got: $(TAILWIND)); see the comment at the top of the Makefile"; exit 1; }
	$(TAILWIND_BUILD)

check-generated: generate css ## fail if the committed *_templ.go or app.css are stale (for CI)
	git diff --exit-code -- '*_templ.go' $(CSS_OUT)

dev: ## live reload for Go, templ and CSS together, browse http://localhost:7331
	$(MAKE) -j2 dev-web dev-css

dev-css: ## rebuild app.css whenever the views change
	$(TAILWIND_BUILD) --watch

dev-web: ## live reload: rebuild on .templ/.go changes, browse http://localhost:7331
	go tool templ generate --watch --proxy=http://127.0.0.1:8080 --cmd="go run ./cmd/sona web"

release: test ## cross-compile sona for Windows, macOS and Linux into dist/
	@rm -rf dist && mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=dist/sona-$(VERSION)-$$os-$$arch$$ext; echo $$out; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$out ./cmd/sona || exit 1; \
	done
	@cd dist && if command -v sha256sum >/dev/null 2>&1; then sha256sum sona-*; else shasum -a 256 sona-*; fi > SHA256SUMS

clean: ## remove build output
	rm -rf bin dist
