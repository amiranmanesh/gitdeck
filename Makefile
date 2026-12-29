# GitDeck: a multi-repo Git control center for macOS.
#   make dev        live-reload the UI against a dev daemon (port 47824, own config)
#   make build      web UI + daemon + GitDeck.app into ./build.noindex
#   make up / down  run the daemon in the background without launchd
#   make install    install the LaunchAgent so the web panel is always on (uninstall to remove)
#   make test       Go tests (race) + Playwright e2e (all 6 viewports)
#   make ci         what GitHub Actions runs: vet, Go tests, UI build, unit + e2e smoke, app build
#   make dist       universal (arm64+x86_64) GitDeck.app + gitdeckd as zips with SHA256SUMS in build.noindex/dist

SHELL := /bin/bash
export PATH := /opt/homebrew/bin:/usr/local/bin:$(PATH)
GOPROXY ?= https://proxy.golang.org,direct
export GOPROXY

# VERSION may come with a leading "v" (a git tag); the binary and the app use the plain number.
# Keep in step with cmd/gitdeckd/main.go, web/package.json and CHANGELOG.md (a test checks it).
VERSION    ?= 0.1.0
VER        := $(patsubst v%,%,$(VERSION))
PORT       ?= 47823
# Spotlight skips folders named *.noindex, so a built GitDeck.app is not listed next to the installed one.
BUILD      := build.noindex
# apps that older checkouts built into ./build, where Spotlight finds them
OLD_APPS   := build/GitDeck.app build/universal/GitDeck.app
DAEMON     := $(BUILD)/gitdeckd
APP        := $(BUILD)/GitDeck.app
WEB_SRC    := $(shell find web/src web/index.html web/vite.config.ts -type f 2>/dev/null)
GO_SRC     := $(shell find cmd internal web/embed.go -name '*.go' 2>/dev/null)
SWIFT_SRC  := $(shell find app/Sources app/Package.swift -type f 2>/dev/null)

# install settings (override LABEL/PREFIX/GITDECK_HOME/PORT to test without touching the real setup)
LABEL      ?= dev.gitdeck.daemon
PREFIX     ?= $(HOME)/.local
LOG        ?= $(HOME)/Library/Logs/$(LABEL).log
PLIST      := $(HOME)/Library/LaunchAgents/$(LABEL).plist
UID_       := $(shell id -u)
DEV_PORT   ?= 47824
DEV_HOME   ?= $(CURDIR)/.dev-home

.PHONY: all help web build app dev up down install uninstall install-app test test-go test-e2e test-unit test-smoke vet ci dist clean

all: build

help:
	@sed -n '1,8p' Makefile

# ---- build ---------------------------------------------------------------------------------

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	@touch web/node_modules

web/dist/index.html: $(WEB_SRC) web/node_modules
	cd web && npm run typecheck && npm run build

web: web/dist/index.html

$(DAEMON): $(GO_SRC) web/dist/index.html go.mod
	@mkdir -p $(BUILD)
	go build -trimpath -ldflags "-s -w -X main.version=$(VER)" -o $@ ./cmd/gitdeckd

app/.build/release/GitDeck: $(SWIFT_SRC)
	cd app && swift build -c release

$(APP): $(DAEMON) app/.build/release/GitDeck packaging/Info.plist.in packaging/AppIcon.icns
	rm -rf $(APP)
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp app/.build/release/GitDeck $(APP)/Contents/MacOS/GitDeck
	cp $(DAEMON) $(APP)/Contents/Resources/gitdeckd
	cp packaging/AppIcon.icns packaging/MenuBarIcon.png packaging/MenuBarIcon@2x.png $(APP)/Contents/Resources/
	sed 's|@VERSION@|$(VER)|' packaging/Info.plist.in > $(APP)/Contents/Info.plist
	@echo "built $(APP) ($(VER)). Unsigned: first launch needs right-click > Open."

app: $(APP)

build: $(DAEMON) $(APP)
	@rm -rf $(OLD_APPS)
	@echo; echo "daemon: $(DAEMON)"; echo "app:    $(APP)"

# ---- develop -------------------------------------------------------------------------------

dev: web/node_modules
	@echo "dev daemon on http://127.0.0.1:$(DEV_PORT)  (config in $(DEV_HOME), UI served from web/dist)"
	@mkdir -p web/dist
	@trap 'kill 0' EXIT INT TERM; \
	 (cd web && npm run watch) & \
	 go run ./cmd/gitdeckd serve --home "$(DEV_HOME)" --port $(DEV_PORT) --ui web/dist

# ---- run in the background without launchd --------------------------------------------------

up: $(DAEMON)
	@if curl -fs --max-time 1 http://127.0.0.1:$(PORT)/api/health >/dev/null; then echo "already running on port $(PORT)"; exit 0; fi
	@nohup $(DAEMON) serve --port $(PORT) >$(BUILD)/gitdeckd.log 2>&1 </dev/null & echo $$! >$(BUILD)/gitdeckd.pid
	@for i in $$(seq 1 50); do curl -fs --max-time 1 http://127.0.0.1:$(PORT)/api/health >/dev/null && break; sleep 0.1; done
	@curl -fs --max-time 1 http://127.0.0.1:$(PORT)/api/health >/dev/null && echo "GitDeck is up: http://127.0.0.1:$(PORT)" || (echo "did not start, see $(BUILD)/gitdeckd.log"; exit 1)

down:
	@if [ -f $(BUILD)/gitdeckd.pid ]; then kill $$(cat $(BUILD)/gitdeckd.pid) 2>/dev/null && echo "stopped"; rm -f $(BUILD)/gitdeckd.pid; else echo "no pid file; nothing started by 'make up'"; fi

# ---- LaunchAgent: the web panel stays reachable while the app is closed ----------------------

install: $(DAEMON)
	@rm -rf $(OLD_APPS)
	@mkdir -p "$(PREFIX)/bin" "$(HOME)/Library/LaunchAgents" "$(dir $(LOG))"
	install -m 755 $(DAEMON) "$(PREFIX)/bin/gitdeckd"
	@extra=""; \
	 extra="$$extra    <string>--port</string>\n    <string>$(PORT)</string>"; \
	 if [ -n "$(GITDECK_HOME)" ]; then extra="$$extra\n    <string>--home</string>\n    <string>$(GITDECK_HOME)</string>"; fi; \
	 sed -e 's|@LABEL@|$(LABEL)|' -e 's|@BIN@|$(PREFIX)/bin/gitdeckd|' -e 's|@LOG@|$(LOG)|' \
	     -e "s|@EXTRA_ARGS@|$$extra|" packaging/dev.gitdeck.daemon.plist.in | sed 's|\\n|\
|g' > "$(PLIST)"
	@plutil -lint "$(PLIST)" >/dev/null
	-@launchctl bootout gui/$(UID_)/$(LABEL) 2>/dev/null
	launchctl bootstrap gui/$(UID_) "$(PLIST)"
	launchctl kickstart -k gui/$(UID_)/$(LABEL)
	@for i in $$(seq 1 60); do curl -fs --max-time 1 http://127.0.0.1:$(PORT)/api/health >/dev/null && break; sleep 0.1; done
	@curl -fs --max-time 1 http://127.0.0.1:$(PORT)/api/health >/dev/null && echo "installed: http://127.0.0.1:$(PORT) is always on (label $(LABEL), log $(LOG))" || (echo "installed but not answering yet, see $(LOG)"; exit 1)

# PURGE=1 also deletes the config and workspace list.
uninstall:
	-@launchctl bootout gui/$(UID_)/$(LABEL) 2>/dev/null
	rm -f "$(PLIST)" "$(PREFIX)/bin/gitdeckd" "$(LOG)"
	@if [ "$(PURGE)" = "1" ]; then rm -rf "$(if $(GITDECK_HOME),$(GITDECK_HOME),$(HOME)/Library/Application Support/gitdeck)"; echo "config removed"; fi
	@echo "uninstalled $(LABEL)"

install-app: $(APP)
	@mkdir -p "$(HOME)/Applications"
	rm -rf "$(HOME)/Applications/GitDeck.app"
	cp -R $(APP) "$(HOME)/Applications/GitDeck.app"
	@echo "copied to ~/Applications/GitDeck.app"

# ---- test ---------------------------------------------------------------------------------

vet:
	gofmt -l cmd internal web | (! grep .) || (echo "gofmt needed"; exit 1)
	go vet ./...

test-go:
	go test -race -count=1 ./...

tests/node_modules: tests/package.json tests/package-lock.json
	cd tests && npm ci --no-audit --no-fund && npx playwright install chromium

test-e2e: web/dist/index.html tests/node_modules
	cd tests && npx playwright test

test: vet test-go test-e2e

test-unit: tests/node_modules
	cd tests && npm run test:unit

# Two viewports (a phone and a desktop) instead of all six; this is what CI runs on every push.
test-smoke: web/dist/index.html tests/node_modules
	cd tests && npx playwright test --project=phone-390 --project=desktop-1280

ci: vet test-go test-unit test-smoke build
	@$(DAEMON) --version
	@echo "ci ok"

# ---- release artifacts ----------------------------------------------------------------------
# Universal binaries (arm64 + x86_64), ad-hoc signed only (no Apple Developer ID, no notarization).
UNI        := $(BUILD)/universal
DIST       := $(BUILD)/dist
GO_LDFLAGS := -s -w -X main.version=$(VER)

dist: web/dist/index.html
	rm -rf $(UNI) $(DIST) $(OLD_APPS)
	mkdir -p $(UNI) $(DIST)
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(GO_LDFLAGS)" -o $(UNI)/gitdeckd-arm64 ./cmd/gitdeckd
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(GO_LDFLAGS)" -o $(UNI)/gitdeckd-amd64 ./cmd/gitdeckd
	lipo -create -output $(UNI)/gitdeckd $(UNI)/gitdeckd-arm64 $(UNI)/gitdeckd-amd64
	rm $(UNI)/gitdeckd-arm64 $(UNI)/gitdeckd-amd64
	cd app && swift build -c release --arch arm64 --arch x86_64
	mkdir -p $(UNI)/GitDeck.app/Contents/MacOS $(UNI)/GitDeck.app/Contents/Resources
	cp "$$(cd app && swift build -c release --arch arm64 --arch x86_64 --show-bin-path)/GitDeck" $(UNI)/GitDeck.app/Contents/MacOS/GitDeck
	cp $(UNI)/gitdeckd $(UNI)/GitDeck.app/Contents/Resources/gitdeckd
	cp packaging/AppIcon.icns packaging/MenuBarIcon.png packaging/MenuBarIcon@2x.png $(UNI)/GitDeck.app/Contents/Resources/
	sed 's|@VERSION@|$(VER)|' packaging/Info.plist.in > $(UNI)/GitDeck.app/Contents/Info.plist
	codesign --force --sign - $(UNI)/gitdeckd
	codesign --force --sign - $(UNI)/GitDeck.app/Contents/Resources/gitdeckd
	codesign --force --sign - $(UNI)/GitDeck.app
	ditto -c -k --keepParent $(UNI)/GitDeck.app $(DIST)/GitDeck-$(VER)-macos-universal.zip
	zip -qj $(DIST)/gitdeckd-$(VER)-macos-universal.zip $(UNI)/gitdeckd LICENSE
	cd $(DIST) && shasum -a 256 *.zip > SHA256SUMS.txt
	@echo; lipo -archs $(UNI)/gitdeckd; $(UNI)/gitdeckd --version; ls -l $(DIST)

clean:
	rm -rf $(BUILD) build app/.build web/dist/assets web/dist/index.html
