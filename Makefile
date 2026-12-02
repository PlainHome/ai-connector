export PATH := $(HOME)/.local/go/bin:$(PATH)

.PHONY: build test proof-p1 proof-p2 proof-p3 proof-p4 proof-p5 proof-p6 proof-p7 proof-p8 \
	proofs proofs-matrix harness-reap spike e2e release release-check winres

build:
	npm --prefix wizard ci
	npm --prefix wizard run build
	go build -trimpath -o bin/plainhome-ai-connector ./cmd/plainhome-ai-connector

test:
	go test ./...
	npm --prefix wizard test -- --run
	npm --prefix wizard run lint

# These targets work only in the full working copy: the zip leaves their folders out.
define NEED
	@if [ ! -f $(1) ]; then echo "make $@: the file $(1) is not here; this target works only in the full project checkout, not in the zip."; exit 1; fi
endef

proof-p1 proof-p2 proof-p3 proof-p5 proof-p6 proof-p8: proof-p%:
	$(call NEED,proofs/doc.go)
	go test -tags proof -count=1 -p 1 -v -run '^TestP$*' ./proofs/

# No test exists for these: they must not "pass" by running nothing.
proof-p4 proof-p7: proof-p%:
	@echo "no automated proof for assumption $*: a person has to try it by hand"; exit 1

proofs:
	$(call NEED,proofs/doc.go)
	go test -tags proof -count=1 -p 1 ./proofs/

proofs-matrix:
	$(call NEED,proofs/doc.go)
	MATRIX_ROLES=previous,stable,beta go test -tags proof -count=1 -p 1 -timeout 60m -run '^TestP2' ./proofs/

harness-reap:
	$(call NEED,test/harness/cmd/hatest/main.go)
	go run ./test/harness/cmd/hatest reap

# The desktop test program (P7): its own module; tests, then three cross-builds.
spike:
	$(call NEED,proofs/doc.go)
	cd proofs/osprompt && go test ./... && go vet ./...
	mkdir -p dist/spike
	cd proofs/osprompt && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o ../../dist/spike/plainhome-ai-connector-spike-windows-amd64.exe .
	cd proofs/osprompt && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o ../../dist/spike/plainhome-ai-connector-spike-macos-arm64 .
	cd proofs/osprompt && CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o ../../dist/spike/plainhome-ai-connector-spike-macos-amd64 .
	cd dist/spike && sha256sum plainhome-ai-connector-spike-* > SHA256SUMS

# End-to-end: the real wizard in headless Chromium against a throwaway Home
# Assistant. Flow and links on stable, then the links again on previous (one
# instance at a time; the global setup starts and removes it).
e2e: build
	$(call NEED,e2e/package.json)
	cd e2e && npm ci --no-audit --no-fund
	cd e2e && E2E_BUILT=1 E2E_ROLE=stable npx playwright test
	cd e2e && E2E_BUILT=1 E2E_ROLE=previous npx playwright test links.spec.ts

# Release builds: static, trimmed, stripped; the embedded wizard is rebuilt first.
RELEASE_TARGETS := linux/amd64 windows/amd64 darwin/arm64 darwin/amd64
VERSION ?= 0.7.0-beta.1

# The programs are built from the working tree but source/ comes from the last commit
# (git archive HEAD): refuse when tracked files differ from it, so that the zip and the
# program are the same version. ALLOW_DIRTY=1 overrides it for local experiments.
# The files named export-ignore in .gitattributes stay out of the zip; --worktree-attributes
# reads that file from the working tree, so it also works before it is committed.
release-check:
	@if [ -z "$(ALLOW_DIRTY)" ] && [ -n "$$(git status --porcelain --untracked-files=no)" ]; then \
		echo "make release: tracked files differ from the last commit, so the source in the zip would not match the program."; \
		echo "Commit first, or run: make release ALLOW_DIRTY=1 (local experiments only; the zip then holds the last commit)."; \
		exit 1; \
	fi

# The published screenshots zip holds ONLY the newest end-to-end set: the folders that `make e2e`
# regenerates for the current version (docs/screenshots/v0.1/<language code>/, one per language in
# catalog/languages.json; the "-existing" variants and the hand-made folders are not published).
# Older sets and anything taken by hand on test machines stay out of both zips.
SCREENSHOT_DIRS := $(shell grep -o '"code":"[^"]*"' catalog/languages.json | cut -d'"' -f4 | sed 's|.*|docs/screenshots/v0.1/&/|' | paste -sd, -)

release: release-check build winres
	rm -rf dist/release
	mkdir -p dist/release
	for t in $(RELEASE_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=; ld="-s -w -X main.version=$(VERSION)"; \
		if [ $$os = windows ]; then ext=.exe; ld="$$ld -H windowsgui"; fi; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$$ld" \
			-o dist/release/plainhome-ai-connector-$$os-$$arch$$ext ./cmd/plainhome-ai-connector || exit 1; \
	done
	# tools/macapp seals each .app with rcodesign (tools/macapp/SIGNING.md) and stops with a
	# clear sentence when the tool is missing, so an unsealed bundle is never shipped.
	for arch in arm64 amd64; do \
		go run ./tools/macapp -exe dist/release/plainhome-ai-connector-darwin-$$arch -version "$(VERSION)" \
			-out dist/release/plainhome-ai-connector-macos-$$arch.zip || exit 1; \
	done
	git archive --worktree-attributes HEAD | go run ./tools/srczip -exe dist/release/plainhome-ai-connector-windows-amd64.exe \
		-out dist/release/plainhome-ai-connector.zip -screens-out dist/release/plainhome-ai-connector-screenshots.zip \
		-screens-keep "$(SCREENSHOT_DIRS)" -screens-root .
	cd dist/release && sha256sum plainhome-ai-connector* > SHA256SUMS

# The Windows resource (icon, name and version shown in Explorer and Task Manager). The
# version is not kept in winres/winres.json: it is taken from VERSION (N.N.N, anything
# after the third number is dropped), so it cannot go stale. `make release` runs this
# before the Windows program is built; the .syso that is committed is the one of the
# last release; after a release it is a modified tracked file, so commit it before the
# next `make release` (release-check refuses a dirty tree). The tool is pinned (MIT; last release 2023-10) and not part of go.mod.
winres:
	@v=$$(echo "$(VERSION)" | sed -E 's/^v?([0-9]+)\.([0-9]+)\.([0-9]+).*/\1.\2.\3.0/'); \
	case "$$v" in [0-9]*.[0-9]*.[0-9]*.0) ;; *) echo "make winres: VERSION must start with N.N.N, got $(VERSION)"; exit 1;; esac; \
	cd winres && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out ../cmd/plainhome-ai-connector/rsrc --arch amd64 --file-version $$v --product-version $$v

# Translations: i18n-status lists what is missing or out of date per language; i18n-check is the strict
# gate for every language folder that ships (fails on anything missing, out of date or wrong).
# `make i18n-stamp LANG_CODE=de` records today's English as the source of every German text:
# run it only after the German has really been brought up to date.
.PHONY: i18n-status i18n-check i18n-stamp
i18n-status:
	go run ./tools/i18n status

i18n-check:
	go run ./tools/i18n check

i18n-stamp:
	go run ./tools/i18n stamp -all $(LANG_CODE)

# The checker reads file names and any text inside a file; it cannot read images, so the pictures in
# the screenshots zip must be looked at by a person before a release is published.
# Anonymity gate over a built release: generic rules (compiled in) plus the private word
# list, over every published file, including zips inside zips and the strings of the
# programs. Fails when dist/release or the list is missing, so it can never pass by
# reading nothing. private/ is kept out of git and out of every release; never publish it.
.PHONY: clean-check
clean-check:
	@if [ ! -d dist/release ]; then echo "make clean-check: dist/release is missing; run make release first."; exit 1; fi
	@if [ ! -f private/forbidden-words.txt ]; then echo "make clean-check: private/forbidden-words.txt is missing (the private word list; never published)."; exit 1; fi
	go run ./tools/cleancheck -summary -words private/forbidden-words.txt \
		dist/release/plainhome-ai-connector.zip dist/release/plainhome-ai-connector-macos-arm64.zip \
		dist/release/plainhome-ai-connector-macos-amd64.zip dist/release/plainhome-ai-connector-linux-amd64 \
		dist/release/plainhome-ai-connector-windows-amd64.exe dist/release/plainhome-ai-connector-screenshots.zip
