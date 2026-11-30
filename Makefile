# CineVault development tasks.
# The version is v<VERSION file>.<build>: the build number is the count of
# commits on the checked-out branch, so it goes up by one with every push.
# Change the VERSION file by hand for a new release line.
BASE    := $(shell cat VERSION 2>/dev/null || echo 0.0.0)
BUILD   := $(shell git rev-list --count HEAD 2>/dev/null || echo 0)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null)$(shell git diff --quiet HEAD -- 2>/dev/null || echo -dirty)
VERSION ?= v$(BASE).$(BUILD)
DB_ENV  ?= $(HOME)/.config/cinevault/db.env
TMDB_ENV ?= $(HOME)/.config/cinevault/tmdb.env
CACHE_ENV ?= $(HOME)/.config/cinevault/cache.env
COMICVINE_ENV ?= $(HOME)/.config/cinevault/comicvine.env
GOOGLEBOOKS_ENV ?= $(HOME)/.config/cinevault/googlebooks.env
TVDB_ENV ?= $(HOME)/.config/cinevault/tvdb.env
BUILTIN_KEYS ?= $(HOME)/.config/cinevault/builtin-keys.env

.PHONY: build release web test test-web test-db vet fmt run

# The web app (web/) is built into internal/webui/static and embedded in the
# server binary, so `build` builds it first.
build: web
	go build -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT)" -o bin/cinevault ./cmd/cinevault

# A release build with the built-in metadata keys (docs/decisions/0004):
# they come from $(BUILTIN_KEYS), a file kept outside the repository (mode
# 600) with BUILTIN_TMDB_TOKEN, BUILTIN_TVDB_KEY, BUILTIN_COMICVINE_KEY,
# BUILTIN_GOOGLE_BOOKS_KEY, BUILTIN_FANART_KEY and BUILTIN_ACOUSTID_APP_KEY. Users can override each
# in Settings → Metadata. Keys built in can be read from the program file.
METAKEYS := github.com/JustinTDCT/CineVault/internal/metakeys
release: web
	@test -f "$(BUILTIN_KEYS)" || { echo "Missing $(BUILTIN_KEYS)"; exit 1; }
	@set -a; . "$(BUILTIN_KEYS)"; set +a; \
	go build -trimpath -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) \
	  -X $(METAKEYS).builtinTMDb=$$BUILTIN_TMDB_TOKEN -X $(METAKEYS).builtinTVDB=$$BUILTIN_TVDB_KEY \
	  -X $(METAKEYS).builtinComicVine=$$BUILTIN_COMICVINE_KEY -X $(METAKEYS).builtinGoogleBooks=$$BUILTIN_GOOGLE_BOOKS_KEY \
	  -X $(METAKEYS).builtinFanart=$$BUILTIN_FANART_KEY -X $(METAKEYS).builtinAcoustIDApp=$$BUILTIN_ACOUSTID_APP_KEY" \
	  -o bin/cinevault ./cmd/cinevault
	@echo "Built bin/cinevault with the built-in keys from $(BUILTIN_KEYS)"

# Reinstalls npm packages only when package-lock.json changes.
web/node_modules/.package-lock.json: web/package-lock.json
	cd web && npm ci --no-audit --no-fund

web: web/node_modules/.package-lock.json
	find internal/webui/static -mindepth 1 ! -name .gitkeep -delete
	cd web && npm run build

test: test-web
	go test ./...

test-web: web/node_modules/.package-lock.json
	cd web && npm test

# Runs the database tests too. Each test creates and drops its own temporary
# database, so the development data is never touched.
test-db:
	@test -f "$(DB_ENV)" || { echo "Missing $(DB_ENV)"; exit 1; }
	@set -a; . "$(DB_ENV)"; set +a; \
	CINEVAULT_TEST_DATABASE_URL="postgres://$$POSTGRES_USER:$$POSTGRES_PASSWORD@127.0.0.1:5432/$$POSTGRES_DB" \
	go test -count=1 ./...
	cd web && npm test

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# Runs the server against the development database container.
# Reads credentials from $(DB_ENV) and, if present, the TMDb token from
# $(TMDB_ENV), the CineVault Cache URL and token from $(CACHE_ENV) and the
# Comic Vine key from $(COMICVINE_ENV), the Google Books key from
# $(GOOGLEBOOKS_ENV) and the TheTVDB key from $(TVDB_ENV)
# (see docs/environment/test-server.md).
run: build
	@test -f "$(DB_ENV)" || { echo "Missing $(DB_ENV)"; exit 1; }
	@set -a; . "$(DB_ENV)"; if [ -f "$(TMDB_ENV)" ]; then . "$(TMDB_ENV)"; fi; if [ -f "$(CACHE_ENV)" ]; then . "$(CACHE_ENV)"; fi; if [ -f "$(COMICVINE_ENV)" ]; then . "$(COMICVINE_ENV)"; fi; if [ -f "$(GOOGLEBOOKS_ENV)" ]; then . "$(GOOGLEBOOKS_ENV)"; fi; if [ -f "$(TVDB_ENV)" ]; then . "$(TVDB_ENV)"; fi; set +a; \
	CINEVAULT_DATABASE_URL="postgres://$$POSTGRES_USER:$$POSTGRES_PASSWORD@127.0.0.1:5432/$$POSTGRES_DB" \
	./bin/cinevault
