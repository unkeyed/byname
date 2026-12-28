DATABASE_URL ?= postgres://byname:byname@localhost:5432/byname?sslmode=disable
BASE_URL ?= http://localhost:8080
GO_TEST_SKIP ?=
GO_PACKAGES ?= ./...
E2E_SETUP_TOKEN ?=

.PHONY: dev test lint build web e2e entity-baseline

# make dev keeps a local ENCRYPTION_KEY in .byname-dev-key (gitignored), so
# secrets stored while developing stay readable across restarts.
dev: web/dist/.gitkeep
	docker compose up -d --wait db
	@test -s .byname-dev-key || openssl rand -base64 32 > .byname-dev-key
	DATABASE_URL='$(DATABASE_URL)' ENCRYPTION_KEY="$$(cat .byname-dev-key)" go run ./cmd/byname

# Some workspace sync tools omit dist, including its tracked placeholder.
# Go needs one file to embed even when the UI hasn't been built.
web/dist/.gitkeep:
	mkdir -p web/dist
	touch $@

test: web/dist/.gitkeep
	go test -skip '$(GO_TEST_SKIP)' $(GO_PACKAGES)

lint: web/dist/.gitkeep
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "run: gofmt -w ."; exit 1; }
	go vet ./...
	go vet -tags e2e ./e2e/
	cd web && npm test
	@! grep -rnE '(^|[ "])([a-z]+:)?overflow-(y-)?(auto|scroll)([ "]|$$)' web/src --include='*.tsx' | grep -v '^web/src/ui.tsx:' || { echo "scroll containers take scrollArea from web/src/ui.tsx"; exit 1; }
	@! grep -rnE '[Aa]bout \$$?\{money\(' web/src || { echo "write an estimate as money(usd, \"about\"), which drops the about for under a cent"; exit 1; }
	@! grep -rnE 'ref=\{\([a-z]+\) *=>[^}]*focus\(' web/src || { echo "focus a field with ref={focusInPlace} from web/src/ui.tsx: an inline ref callback runs on every render and steals focus while typing"; exit 1; }
	@! grep -rnE '\$$[0-9]+\.[0-9]{3,}' docs || { echo "docs write money in whole cents, as the app does: give a price under a cent per 1,000"; exit 1; }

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
