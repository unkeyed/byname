DATABASE_URL ?= postgres://byname:byname@localhost:5432/byname?sslmode=disable
BASE_URL ?= http://localhost:8080
GO_TEST_SKIP ?=
GO_PACKAGES ?= ./...
E2E_SETUP_TOKEN ?=

.DEFAULT_GOAL := dev
.PHONY: dev test test-with-db lint build web e2e entity-baseline

# Some synced workspaces exclude dist even though its placeholder is tracked.
# Go needs a match for all:dist before the first frontend build.
web/dist/.gitkeep:
	mkdir -p web/dist
	touch $@

# make dev keeps a local ENCRYPTION_KEY in .byname-dev-key (gitignored), so
# secrets stored while developing stay readable across restarts.
dev: web/dist/.gitkeep
	docker compose up -d --wait db
	@test -s .byname-dev-key || openssl rand -base64 32 > .byname-dev-key
	DATABASE_URL='$(DATABASE_URL)' ENCRYPTION_KEY="$$(cat .byname-dev-key)" go run ./cmd/byname

test: web/dist/.gitkeep
	go test -skip '$(GO_TEST_SKIP)' $(GO_PACKAGES)

test-with-db:
	docker compose up -d --wait db
	$(MAKE) test

# Keep the disposable cluster warm between runs. Compose chooses a free port.
.PHONY: test-fast
test-fast: web/dist/.gitkeep
	docker compose up -d --wait test-db
	@set -e; addr=$$(docker compose port test-db 5432); \
		template=byname_template_$$$$; \
		docker compose exec -T test-db createdb -U byname "$$template"; \
		trap 'docker compose exec -T test-db dropdb -U byname "$$template"' EXIT; \
		MIGRATION_DATABASE_URL="postgres://byname:byname@$$addr/$$template?sslmode=disable" \
			go run ./cmd/byname migrate; \
		BYNAME_TEST_TEMPLATE="$$template" \
		TEST_DATABASE_URL="postgres://byname:byname@$$addr/byname?sslmode=disable" \
		go test -skip '$(GO_TEST_SKIP)' $(TEST_FLAGS) $(or $(PKG),./...)

lint: web/dist/.gitkeep
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "run: gofmt -w ."; exit 1; }
	go vet ./...
	go vet -tags e2e ./e2e/
	cd web && npm test
	@! grep -rnE '(^|[ "])([a-z]+:)?overflow-(y-)?(auto|scroll)([ "]|$$)' web/src --include='*.tsx' | grep -v '^web/src/ui.tsx:' || { echo "scroll containers take scrollArea from web/src/ui.tsx"; exit 1; }
	@! grep -rnE '[Aa]bout \$$?\{money\(' web/src || { echo "write an estimate as money(usd, \"about\"), which drops the about for under a cent"; exit 1; }
	@! grep -rnE 'ref=\{\([a-z]+\) *=>[^}]*focus\(' web/src || { echo "focus a field with ref={focusInPlace} from web/src/ui.tsx: an inline ref callback runs on every render and steals focus while typing"; exit 1; }
	@! grep -rnE '\$$[0-9]+\.[0-9]{3,}' docs || { echo "docs write money in whole cents, as the app does: give a price under a cent per 1,000"; exit 1; }

.PHONY: web-fast
web-fast:
	cd web && node build-if-changed.mjs

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -o bin/byname ./cmd/byname

e2e:
	BASE_URL='$(BASE_URL)' E2E_SETUP_TOKEN='$(E2E_SETUP_TOKEN)' go test -tags e2e -count=1 -v ./e2e/

# Rewrites the entity track's baseline from the global migrations, on
# the docker compose Postgres. Run it only before the baseline is released.
entity-baseline:
	docker compose up -d --wait db
	DATABASE_URL='$(DATABASE_URL)' go run ./internal/db/genbaseline internal/db/migrations/entity/000_baseline.sql
