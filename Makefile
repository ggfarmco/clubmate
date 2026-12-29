VERSION ?= 0.0.0-dev
COMMIT ?= $(shell git rev-parse HEAD)
FLAVOR ?= dev
RELAY_URL ?= https://clubmate-push.exe.xyz
LDFLAGS = -X clubmate/internal/buildinfo.Version=$(VERSION) -X clubmate/internal/buildinfo.Commit=$(COMMIT) -X clubmate/internal/buildinfo.Flavor=$(FLAVOR) -X clubmate/internal/buildinfo.RelayURL=$(RELAY_URL)
MACOS_MIN = 26.0
GO_ENV = MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) CGO_CFLAGS="-O2 -g -mmacosx-version-min=$(MACOS_MIN)" CGO_LDFLAGS="-O2 -g -mmacosx-version-min=$(MACOS_MIN)"
GO_STRIP = $(if $(filter release,$(FLAVOR)),-trimpath -ldflags "-s -w $(LDFLAGS)",-ldflags "$(LDFLAGS)")
GO_BUILD = $(GO_ENV) go build $(GO_STRIP)
DEV_SIGN_IDENTITY ?= $(shell security find-identity -p codesigning -v 2>/dev/null | awk '/"Apple Development: / {print $$2; exit}')

build:
	rm -rf bin/plugins
	$(GO_BUILD) -o bin/ ./cmd/...
	$(GO_BUILD) -o bin/plugins/terminals/terminals ./plugins/terminals
	cp plugins/terminals/plugin.json bin/plugins/terminals/
	$(GO_BUILD) -o bin/plugins/editor-nvim/editor-nvim ./plugins/editor-nvim
	cp plugins/editor-nvim/plugin.json bin/plugins/editor-nvim/
	$(GO_BUILD) -o bin/plugins/editors/editors ./plugins/editors
	cp plugins/editors/plugin.json bin/plugins/editors/
	$(GO_BUILD) -o bin/plugins/git/git ./plugins/git
	cp plugins/git/plugin.json bin/plugins/git/
	$(GO_BUILD) -o bin/plugins/processes/processes ./plugins/processes
	cp plugins/processes/plugin.json bin/plugins/processes/
	$(GO_BUILD) -o bin/plugins/search/search ./plugins/search
	cp plugins/search/plugin.json bin/plugins/search/
	$(GO_BUILD) -o bin/plugins/agents/agents ./plugins/agents
	$(GO_BUILD) -o bin/plugins/agents/tool-hook ./plugins/agents/toolhook
	cp plugins/agents/plugin.json bin/plugins/agents/
	$(GO_BUILD) -o bin/plugins/remote/remote ./plugins/remote
	cp plugins/remote/plugin.json bin/plugins/remote/
	$(GO_BUILD) -o bin/plugins/cron/cron ./plugins/cron
	cp plugins/cron/plugin.json bin/plugins/cron/
	$(GO_BUILD) -o bin/plugins/triggers/triggers ./plugins/triggers
	cp plugins/triggers/plugin.json bin/plugins/triggers/
	$(GO_BUILD) -o bin/plugins/hooks/hooks ./plugins/hooks
	cp plugins/hooks/plugin.json bin/plugins/hooks/
	$(GO_BUILD) -o bin/plugins/backlog/backlog ./plugins/backlog
	cp plugins/backlog/plugin.json bin/plugins/backlog/
	$(GO_BUILD) -o bin/plugins/docs/docs ./plugins/docs
	cp plugins/docs/plugin.json bin/plugins/docs/
	rm -rf bin/plugins/graphs
	$(GO_BUILD) -o bin/plugins/wiki/wiki ./plugins/wiki
	cp plugins/wiki/plugin.json bin/plugins/wiki/
	$(GO_BUILD) -o bin/plugins/voice/voice ./plugins/voice
	cp plugins/voice/plugin.json bin/plugins/voice/
	$(GO_BUILD) -o bin/plugins/awake/awake ./plugins/awake
	cp plugins/awake/plugin.json bin/plugins/awake/
	$(GO_BUILD) -o bin/plugins/metrics/metrics ./plugins/metrics
	cp plugins/metrics/plugin.json bin/plugins/metrics/
	$(GO_BUILD) -o bin/plugins/memory/memory ./plugins/memory
	cp plugins/memory/plugin.json bin/plugins/memory/
	$(GO_BUILD) -o bin/plugins/factory/factory ./plugins/factory
	cp plugins/factory/plugin.json bin/plugins/factory/
	$(GO_BUILD) -o bin/plugins/capture/capture ./plugins/capture
	cp plugins/capture/plugin.json bin/plugins/capture/
	$(GO_BUILD) -o bin/plugins/secrets/secrets ./plugins/secrets
	cp plugins/secrets/plugin.json bin/plugins/secrets/
	rsync -a --exclude '__pycache__' --exclude '.pytest_cache' --exclude 'test_*' plugins/voice/asr plugins/voice/tts plugins/voice/turn bin/plugins/voice/

run-core: build
	bin/clubmate-core

hooks:
	common="$$(cd "$$(git rev-parse --git-common-dir)" && pwd -P)" && ln -sf "$$(dirname "$$common")/scripts/githooks/post-commit" "$$common/hooks/post-commit" && ln -sf "$$(dirname "$$common")/scripts/githooks/commit-msg" "$$common/hooks/commit-msg"

test:
	go test -race -timeout 20m $$(go list ./... | grep -v /dist/)
	cd third_party/jsonrpc2 && go test ./...
	scripts/release/ship-test.sh
	scripts/release/ship-local-test.sh
	scripts/disk-cleanup-test.sh
	scripts/check-private-test.sh
	scripts/land-test-test.sh
	scripts/release/deltas-test.sh
	scripts/ghosttykit-test.sh
	scripts/release/check-workflows.sh
	scripts/hooks/pretooluse-test.sh
	$(MAKE) document-test
	$(MAKE) lint-tests
	$(MAKE) lint-copies
	$(MAKE) lint-colours

BASE ?= $(shell git merge-base HEAD main)

test-stress:
	scripts/test-stress.sh $(BASE)

lint: lint-tests lint-copies lint-structure lint-colours
	scripts/check-private.sh
	go vet ./...

lint-tests:
	go run ./tools/testlint $$(go list ./... | grep -v /dist/)

lint-copies:
	go run ./tools/duplint

lint-structure:
	go run ./tools/archlint

colours:
	go run ./tools/colourgen

lint-colours:
	go run ./tools/colourgen -check
	go run ./tools/colourlint

push-relay:
	go build -o bin/clubmate-push-relay ./cmd/clubmate-push-relay

push-relay-linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o bin/linux-amd64/clubmate-push-relay ./cmd/clubmate-push-relay

board-server:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/clubmate-board-server ./cmd/clubmate-board-server

board-server-linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/linux-amd64/clubmate-board-server ./cmd/clubmate-board-server

ghostty:
	scripts/build-ghostty.sh

app: ghostty
	cd client && xcodegen generate && xcodebuild -project Clubmate.xcodeproj -scheme Clubmate -configuration Debug -derivedDataPath ../build/DerivedData MARKETING_VERSION=$(VERSION) CLUBMATE_COMMIT=$(COMMIT) $(if $(DEV_SIGN_IDENTITY),CODE_SIGN_IDENTITY=$(DEV_SIGN_IDENTITY) CODE_SIGN_STYLE=Manual) build

app-release: ghostty
	cd client && xcodegen generate && xcodebuild -project Clubmate.xcodeproj -scheme Clubmate -configuration Release -derivedDataPath ../build/DerivedData MARKETING_VERSION=$(VERSION) CLUBMATE_COMMIT=$(COMMIT) CLUBMATE_FLAVOR=release build

run-app:
	open "build/DerivedData/Build/Products/Debug/Clubmate Dev.app"

protocol-test:
	cd client/ClubmateProtocol && swift test

document-test:
	cd client/ClubmateDocument && swift test

shared-test:
	cd client/ClubmateShared && swift test

client-test:
	cd client/ClubmateClient && swift test

kit-test: protocol-test shared-test client-test
	cd client/ClubmateKit && swift test

nvim-distro:
	scripts/vendor-tools.sh build/resources
	MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) scripts/vendor-nvim-distro.sh build/resources

nvim-test: nvim-distro
	CLUBMATE_TEST_RESOURCES=$(CURDIR)/build/resources go test ./nvim-distro/...

bundle-smoke:
	$(GO_ENV) CLUBMATE_TEST_RESOURCES="$(RESOURCES)" CLUBMATE_TEST_BUNDLE=1 go test -count=1 -run '^TestBundledAppSmoke$$' ./nvim-distro/

gallery-smoke:
	rm -rf build/gallery-smoke && mkdir -p build/gallery-smoke
	scripts/test-app.sh start gallery-smoke -- --sdui-gallery
	scripts/test-app.sh cm gallery-smoke -- ui snapshot --out $(CURDIR)/build/gallery-smoke; status=$$?; scripts/test-app.sh stop gallery-smoke; exit $$status

companion-kit-test:
	cd client/CompanionKit && swift test


companion:
	cd client && xcodegen generate --spec companion.yml && xcodebuild -project Companion.xcodeproj -scheme Companion -sdk iphonesimulator -configuration Debug -derivedDataPath ../build/CompanionDerivedData CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual build

companion-archive:
	scripts/companion-release/build.sh archive

companion-validate:
	scripts/companion-release/build.sh validate

companion-upload:
	scripts/companion-release/build.sh upload

companion-store:
	go run ./scripts/companion-release/asc $(or $(ASC_CMD),plan)

COMPANION_SIM ?= cm-companion-ui
COMPANION_SIM_TYPE ?= iPhone 18 Pro

companion-ui-test:
	@scripts/sim.sh reap; \
	udid=$$(xcrun simctl list devices | grep " $(COMPANION_SIM) (" | grep -oE '[0-9A-F-]{36}' | head -1); \
	[ -n "$$udid" ] || udid=$$(xcrun simctl create $(COMPANION_SIM) "$(COMPANION_SIM_TYPE)"); \
	trap "xcrun simctl shutdown $$udid 2>/dev/null" EXIT; \
	xcrun simctl shutdown $$udid 2>/dev/null; \
	xcrun simctl erase $$udid && xcrun simctl boot $$udid && xcrun simctl bootstatus $$udid >/dev/null && \
	xcrun simctl spawn $$udid defaults write com.apple.keyboard.preferences DidShowContinuousPathIntroduction -bool true && \
	xcrun simctl addmedia $$udid scripts/fixtures/sim-photo.png && \
	files="$$(xcrun simctl get_app_container $$udid com.apple.DocumentsApp groups | awk '/FileProvider.LocalStorage/ {print $$2}')/File Provider Storage" && \
	mkdir -p "$$files" && printf 'PK\005\006' > "$$files/crash-logs.zip" && \
	cd client && xcodegen generate --spec companion.yml && \
	xcodebuild test -project Companion.xcodeproj -scheme Companion -destination id=$$udid -parallel-testing-enabled NO -retry-tests-on-failure -test-iterations 2 -configuration Debug -derivedDataPath ../build/CompanionDerivedData CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual

COMPANION_E2E_SIM ?= cm-e2e

companion-e2e: build
	scripts/companion-e2e/run.sh $(COMPANION_E2E_SIM) "$(COMPANION_SIM_TYPE)"

.PHONY: build run-core hooks test document-test test-stress lint lint-tests lint-copies lint-structure colours lint-colours push-relay push-relay-linux board-server board-server-linux ghostty app app-release run-app protocol-test shared-test kit-test client-test nvim-distro nvim-test bundle-smoke gallery-smoke companion-kit-test companion companion-archive companion-validate companion-upload companion-store companion-ui-test companion-e2e mac-ui-test

mac-ui-test:
	mkdir -p build/mac-ui
	go build -o build/mac-ui/fakeagent ./plugins/agents/internal/fakeagent
	CLUBMATE_TEST_APP="$(CURDIR)/build/DerivedData/Build/Products/Debug/Clubmate Dev.app" caffeinate -d -u go test -count=1 -p 1 -timeout 40m -v ./internal/macui/ $(if $(RUN),-run '$(RUN)')

# Keep the server inventory derived from the same manifests as the desktop.
SERVER_PLUGINS := $(patsubst %/plugin.json,./%,$(wildcard plugins/*/plugin.json))
SERVER_TARGETS := ./cmd/... $(SERVER_PLUGINS) ./plugins/agents/toolhook
SERVER_ARCH ?= arm64

.PHONY: linux-check
linux-check:
	GOOS=linux GOARCH=$(SERVER_ARCH) CGO_ENABLED=0 go build -o /dev/null $(SERVER_TARGETS)
