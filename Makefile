# Run `make help` for the list of commands.
.DEFAULT_GOAL := help

# Prefix of the containers and volumes these commands create.
DOCKER_PREFIX ?= plotgres-dev
JOBS ?= 4
GOTESTFLAGS ?=

GO_VERSION := $(shell sed -n 's/^go //p' go.mod)
LINT_VERSION := $(shell cat .golangci-lint-version)

export DOCKER_PREFIX
# The development server has a fixed key, and accepts only one of the two.
unexport PLOTGRES_ENCRYPTION_KEY_FILE
export PLOTGRES_DEV_DB_PORT ?= 54329
export PLOTGRES_DEV_PORT ?= 8080
export PLOTGRES_DEV_WEB_PORT ?= 5173
export PLOTGRES_PUBLIC_URL ?= http://localhost:$(PLOTGRES_DEV_WEB_PORT)
COMPOSE := docker compose --project-name $(DOCKER_PREFIX) --file compose.dev.yaml

# Use the host's Go if there is one, otherwise the official image. GO_DB can
# reach the development PostgreSQL, GO_SERVER can also be reached from the host.
ifneq ($(shell command -v go 2>/dev/null),)
GO := go
GO_DB := go
GO_SERVER := PLOTGRES_LISTEN_ADDRESS=127.0.0.1:$(PLOTGRES_DEV_PORT) go
DEV_DB_HOST := 127.0.0.1:$(PLOTGRES_DEV_DB_PORT)
else
GO_IMAGE := golang:$(GO_VERSION)-alpine
# The init process passes Ctrl-C to the whole process group, as a terminal does.
DOCKER_GO = docker run --rm --name $(DOCKER_PREFIX)-$@ --init --env TINI_KILL_PROCESS_GROUP=1 \
	--volume "$(CURDIR):/src" --workdir /src \
	--volume $(DOCKER_PREFIX)-go-mod:/go/pkg/mod \
	--volume $(DOCKER_PREFIX)-go-build:/root/.cache/go-build \
	--env CGO_ENABLED=0
GO = $(DOCKER_GO) $(GO_IMAGE) go
# Every PLOTGRES_ variable of the caller, except the two whose values are only
# valid on the host: the container has its own address and cannot see the file.
SERVER_ENV = DATABASE_URL PLOTGRES_ENCRYPTION_KEY $(filter-out PLOTGRES_LISTEN_ADDRESS PLOTGRES_ENCRYPTION_KEY_FILE, \
	$(filter PLOTGRES_%,$(.VARIABLES)))
GO_DB = $(DOCKER_GO) --network $(DOCKER_PREFIX)_default $(addprefix --env ,$(sort $(SERVER_ENV))) $(GO_IMAGE) go
GO_SERVER = $(subst $(GO_IMAGE),--publish 127.0.0.1:$(PLOTGRES_DEV_PORT):8080 $(GO_IMAGE),$(GO_DB))
DEV_DB_HOST := postgres:5432
endif

DEV_DATABASE_URL := postgres://plotgres:plotgres@$(DEV_DB_HOST)/plotgres?sslmode=disable
export PLOTGRES_TEST_DATABASE_URL ?= $(DEV_DATABASE_URL)

# Group the output of parallel jobs where make supports it (not on macOS).
PARALLEL := --no-print-directory -j$(JOBS) $(if $(filter output-sync,$(.FEATURES)),--output-sync=target)

WEB := cd web &&
WEB_DEPS := web/node_modules/.modules.yaml

$(WEB_DEPS): web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml
	$(WEB) pnpm install --frozen-lockfile
	@touch $@

SITE := cd website &&
SITE_DEPS := website/node_modules/.modules.yaml

$(SITE_DEPS): website/package.json website/pnpm-lock.yaml website/pnpm-workspace.yaml
	$(SITE) pnpm install --frozen-lockfile
	@touch $@

.PHONY: help
help: ## Show this list
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "%-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: dev
dev: db-up $(WEB_DEPS) ## Start PostgreSQL, the server and the web app
	@echo "Open http://localhost:$(PLOTGRES_DEV_WEB_PORT)"
	@$(MAKE) --no-print-directory -j2 dev-server dev-web

.PHONY: dev-server
dev-server: export DATABASE_URL = $(DEV_DATABASE_URL)
# A fixed key is acceptable only because development data is disposable.
dev-server: export PLOTGRES_ENCRYPTION_KEY = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
dev-server:
	$(GO_SERVER) run ./cmd/plotgres

.PHONY: dev-web
dev-web: $(WEB_DEPS)
	$(WEB) pnpm dev

.PHONY: db-up
db-up: ## Start the development PostgreSQL
	@$(COMPOSE) up --detach --wait --quiet-pull

.PHONY: db-down
db-down: ## Stop the development PostgreSQL, keeping its data
	@$(COMPOSE) down

.PHONY: clean
clean: ## Remove build output and the development containers, data and caches
	$(COMPOSE) down --volumes
	docker volume rm --force $(DOCKER_PREFIX)-go-mod $(DOCKER_PREFIX)-go-build $(DOCKER_PREFIX)-lint
	rm -rf bin web/dist website/dist website/.astro

.PHONY: check
check: db-up $(WEB_DEPS) ## Run every check, in parallel
	@$(MAKE) $(PARALLEL) lint-go test-unit test-integration lint-web typecheck-web test-web build-web
	@echo "All checks passed."

.PHONY: lint-go
lint-go: ## Lint the Go code
	docker run --rm --name $(DOCKER_PREFIX)-$@ --volume "$(CURDIR):/src:ro" --workdir /src \
		--volume $(DOCKER_PREFIX)-lint:/root/.cache \
		golangci/golangci-lint:v$(LINT_VERSION)-alpine golangci-lint run

.PHONY: test-unit
test-unit: ## Run the Go tests that need no database
	$(GO) test $(GOTESTFLAGS) ./...

.PHONY: test-integration
test-integration: db-up ## Run all Go tests, with a real PostgreSQL
	$(GO_DB) test $(GOTESTFLAGS) -count=1 -tags integration ./...

.PHONY: lint-web
lint-web: $(WEB_DEPS) ## Lint the web app
	$(WEB) pnpm lint

.PHONY: typecheck-web
typecheck-web: $(WEB_DEPS) ## Check the types of the web app
	$(WEB) pnpm typecheck

.PHONY: test-web
test-web: $(WEB_DEPS) ## Test the web app
	$(WEB) pnpm test

.PHONY: build-web
build-web: $(WEB_DEPS) ## Build the web app
	$(WEB) pnpm build

.PHONY: build
build: build-web ## Build the binary for this machine's architecture (Linux when using the Go image)
	@mkdir -p bin # Otherwise the container creates it, owned by root.
	CGO_ENABLED=0 $(GO) build -trimpath -tags webapp -ldflags '-s -w' -o bin/plotgres ./cmd/plotgres

.PHONY: image
image: ## Build the container image as plotgres:dev
	docker build --tag plotgres:dev .

.PHONY: smoke-test
smoke-test: image ## Test the container image against a fresh PostgreSQL
	scripts/smoke-test.sh plotgres:dev

.PHONY: site
site: $(SITE_DEPS) ## Build the public website into website/dist
	$(SITE) pnpm build

.PHONY: site-check
site-check: site ## Build the public website and check its links, requests and examples
	$(SITE) pnpm check

.PHONY: site-dev
site-dev: $(SITE_DEPS) ## Show the public website while you change it
	$(SITE) pnpm dev
