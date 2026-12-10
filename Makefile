-include .env
export

# golangci-lint, pinned here and in CI.
GOLANGCI_LINT = go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

.PHONY: help
help:
	@echo "Usage:"
	@sed -n 's/^##//p' Makefile | column -t -s ':' |  sed -e 's/^/ /'

.PHONY: confirm
confirm:
	@echo -n "Are you sure? [y/N] " && read ans && [ $${ans:-N} = y ]

## run: run the app (http://localhost:8080)
.PHONY: run
run: assets
	go run ./cmd/www

## run/admin: run the admin site, locally only (http://localhost:4001)
.PHONY: run/admin
run/admin: assets
	go run ./cmd/admin

## build: build both binaries into bin/
.PHONY: build
build: assets
	go build -o bin/www ./cmd/www
	go build -o bin/admin ./cmd/admin

## test: run tests, the frontend's and the email Worker's too (database tests are skipped unless RSS_TEST_DB_DSN is set)
.PHONY: test
test: assets test/web test/email-worker
	go test ./...

## check: fast pre-push checks, seconds when warm: format, vet, lint, migrations, commit messages, cached Go tests (no -race), and the frontend's and the Worker's checks when their files changed; CI runs everything
.PHONY: check
check: check/go check/git web/node_modules/.checked infra/email-worker/node_modules/.checked

.PHONY: check/go
check/go: assets
	@out=$$(gofmt -l $$(git ls-files '*.go')); test -z "$$out" || { echo "gofmt needed:"; echo "$$out"; exit 1; }
	go mod tidy -diff
	go vet ./...
	go tool staticcheck ./...
	$(GOLANGCI_LINT) run
	@if [ -n "$$RSS_TEST_DB_DSN" ]; then go run ./cmd/www migrate -db-dsn "$$RSS_TEST_DB_DSN"; \
	else echo "note: RSS_TEST_DB_DSN is unset, so database tests are skipped (CI runs them)"; fi
	go test ./...

# CI's migration and commit-message rules, against the origin/main this branch was last rebased on.
.PHONY: check/git
check/git:
	@dups=$$(ls migrations/*.sql | sed -E 's#^migrations/0*([0-9]+)_.*#\1#' | sort | uniq -d); \
	test -z "$$dups" || { echo "Migration version used twice: $$dups (the later one takes the next free number)"; exit 1; }
	@git rev-parse -q --verify origin/main >/dev/null || git fetch -q --no-tags origin main:refs/remotes/origin/main 2>/dev/null || true
	@if ! git merge-base origin/main HEAD >/dev/null 2>&1; then echo "note: no merge base with origin/main, so the migrations-on-main and commit-message checks are skipped"; exit 0; fi; \
	edited=$$(git diff --diff-filter=MDR --name-only origin/main...HEAD -- migrations/); \
	test -z "$$edited" || { echo "Migrations on main are never edited; add a new one: $$edited"; exit 1; }; \
	if git log --format=%B origin/main..HEAD | grep -nE 'claude\.ai/code/session_|^Claude-Session:'; then \
		echo "Commit messages link a Claude session; this repository is public. Reword them, e.g.:"; \
		echo "  git rebase origin/main --exec 'git log -1 --format=%B | grep -v \"^Claude-Session:\" | git commit --amend -q -F -'"; \
		exit 1; fi

# The npm projects' checks, again only when one of their files changes
# (npm ci rewrites node_modules, so a fresh install checks again).
npm_check = npm --prefix $(1) run typecheck && npm --prefix $(1) run format:check && npm --prefix $(1) run lint && npm --prefix $(1) test

web/node_modules/.checked: $(wildcard $(shell git ls-files -co --exclude-standard web)) web/node_modules/.package-lock.json
	$(call npm_check,web)
	@touch $@

infra/email-worker/node_modules/.checked: $(wildcard $(shell git ls-files -co --exclude-standard infra/email-worker)) infra/email-worker/node_modules/.package-lock.json
	$(call npm_check,infra/email-worker)
	@touch $@

## test/web: run the frontend tests
.PHONY: test/web
test/web: web/node_modules/.package-lock.json
	npm --prefix web test

## test/email-worker: run the inbound email Worker's tests
.PHONY: test/email-worker
test/email-worker: infra/email-worker/node_modules/.package-lock.json
	npm --prefix infra/email-worker test

## lint: check the project's conventions: golangci-lint for Go, oxlint and Stylelint for the frontend
.PHONY: lint
lint: lint/go lint/web

## lint/go: run golangci-lint (its version is pinned here and in CI)
.PHONY: lint/go
lint/go: assets
	$(GOLANGCI_LINT) run

## lint/web: run oxlint on the frontend's TypeScript and Stylelint on its CSS
.PHONY: lint/web
lint/web: web/node_modules/.package-lock.json
	npm --prefix web run lint

## test/db: run all tests, including database tests, against the local database
.PHONY: test/db
test/db: assets db/check
	RSS_TEST_DB_DSN=${RSS_DB_DSN} go test -count=1 ./...

## docker/build: build the container image, tagged rss, with the current commit as its version
.PHONY: docker/build
docker/build:
	docker build --build-arg VERSION=$$(git rev-parse HEAD) -t rss .

## docker/build/admin: build the admin's container image, tagged rss-admin, with the current commit as its version
.PHONY: docker/build/admin
docker/build/admin:
	docker build --build-arg VERSION=$$(git rev-parse HEAD) --target admin -t rss-admin .

## inbound/post to=$1 file=$2: post an .eml file to the local app's POST /inbound/email for address $1, signed with RSS_INBOUND_SECRET
.PHONY: inbound/post
inbound/post:
	@test -n "$$RSS_INBOUND_SECRET" || { echo "Set RSS_INBOUND_SECRET (and RSS_NEWSLETTER_DOMAIN) in .env"; exit 1; }
	@test -n "${to}" && test -f "${file}" || { echo "Usage: make inbound/post to=<address> file=<message.eml>"; exit 1; }
	@t=$$(date +%s); \
	sig=$$({ printf '%s\n%s\n' "$$t" "${to}"; cat "${file}"; } | openssl dgst -sha256 -hmac "$$RSS_INBOUND_SECRET" -r | cut -d' ' -f1); \
	curl -sS -o /dev/null -w '%{http_code}\n' --data-binary @"${file}" \
		-H 'Content-Type: message/rfc822' -H "X-Inbound-To: ${to}" -H "X-Inbound-Signature: t=$$t,v1=$$sig" \
		"$${RSS_INBOUND_URL:-http://localhost:$${RSS_PORT:-8080}/inbound/email}"

.PHONY: clean
clean:
	rm -rf bin web/dist infra/email-worker/dist

# ==================================================================================== #
# FRONTEND
# ==================================================================================== #

# npm ci, again only when package-lock.json changes (npm writes this file).
web/node_modules/.package-lock.json: web/package-lock.json
	npm --prefix web ci

# The build, again only when its sources change, so an unchanged build is instant.
# npm run build writes the reader's build (web/dist/app), then the admin's
# (web/dist/admin): the admin's manifest is the last file it writes.
web/dist/admin/.vite/manifest.json: $(shell find web/app web/admin web/shared -type f) web/vite.config.ts web/vite.admin.config.ts web/node_modules/.package-lock.json
	npm --prefix web run build

## assets: build the frontend into web/dist (the reader's and the admin's)
.PHONY: assets
assets: web/dist/admin/.vite/manifest.json

## assets/watch: rebuild the frontend on every change (restart go run to pick it up)
.PHONY: assets/watch
assets/watch: web/node_modules/.package-lock.json
	npm --prefix web run watch

# ==================================================================================== #
# THE INBOUND EMAIL WORKER
# ==================================================================================== #

infra/email-worker/node_modules/.package-lock.json: infra/email-worker/package-lock.json
	npm --prefix infra/email-worker ci

infra/email-worker/dist/worker.js: infra/email-worker/worker.ts infra/email-worker/tsconfig.json infra/email-worker/tsconfig.build.json infra/email-worker/node_modules/.package-lock.json
	npm --prefix infra/email-worker run build

## email-worker: build the inbound email Worker into infra/email-worker/dist, which Terraform uploads
.PHONY: email-worker
email-worker: infra/email-worker/dist/worker.js

# ==================================================================================== #
# DATABASE
# ==================================================================================== #

## db/start: start the database and Mailpit containers
.PHONY: db/start
db/start:
	docker compose up -d

## db/stop: stop the database and Mailpit containers
.PHONY: db/stop
db/stop:
	docker compose down

## db/reset: destroy the database and rebuild from scratch
.PHONY: db/reset
db/reset: confirm assets
	docker compose down -v
	docker compose up -d
	@echo "Waiting for database to be ready..."
	@until docker compose exec postgres pg_isready -U rssapp > /dev/null 2>&1; do sleep 0.5; done
	@echo "Running up migrations..."
	go run ./cmd/www migrate
	@if [ -n "$$RSS_DEV_EMAIL" ]; then $(MAKE) db/seed; fi

## db/seed: create your account from RSS_DEV_EMAIL and RSS_DEV_PASSWORD in .env
.PHONY: db/seed
db/seed: assets db/check
	@test -n "$$RSS_DEV_EMAIL" && test -n "$$RSS_DEV_PASSWORD" || { echo "Set RSS_DEV_EMAIL and RSS_DEV_PASSWORD in .env"; exit 1; }
	@printf '%s\n' "$$RSS_DEV_PASSWORD" | go run ./cmd/admin create-user -name "$${RSS_DEV_NAME:-Dev}" -email "$$RSS_DEV_EMAIL"

## db/loadseed: seed the local database at realistic scale (1,000 feeds, 2 years), then measure the reading queries
.PHONY: db/loadseed
db/loadseed: db/check
	go run ./tools/loadseed

## db/loadseed/measure: measure the reading queries against an earlier db/loadseed
.PHONY: db/loadseed/measure
db/loadseed/measure: db/check
	go run ./tools/loadseed -measure

.PHONY: db/check
db/check:
	@docker compose ps --status running | grep -q postgres || (echo "Error: Database is not running. Run 'make db/start' first." && exit 1)

## db/psql: connect to the database using psql
.PHONY: db/psql
db/psql: db/check
	psql ${RSS_DB_DSN}

## db/migrations/new name=$1: create a new database migration
.PHONY: db/migrations/new
db/migrations/new:
	@echo "Creating migration files for ${name}..."
	goose -s -dir ./migrations create ${name} sql

## db/migrations/up: apply all up database migrations
.PHONY: db/migrations/up
db/migrations/up: assets db/check confirm
	@echo "Running up migrations..."
	go run ./cmd/www migrate

## db/migrations/down: apply all down database migrations
.PHONY: db/migrations/down
db/migrations/down: db/check confirm
	@echo "Running down migrations..."
	goose -dir ./migrations postgres ${RSS_DB_DSN} down
