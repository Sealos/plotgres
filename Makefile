# Run `make help` for the list of commands.
.DEFAULT_GOAL := help

# Prefix of the containers and volumes these commands create.
DOCKER_PREFIX ?= plotgres-dev
# Commands below delete what this names, so no target runs with an unexpected
# value. PREFIX_REST is what is left without all the accepted characters.
PREFIX_REST := $(DOCKER_PREFIX)
$(foreach character,a b c d e f g h i j k l m n o p q r s t u v w x y z 0 1 2 3 4 5 6 7 8 9 - _,\
	$(eval PREFIX_REST := $$(subst $(character),,$$(PREFIX_REST))))
ifneq ($(if $(DOCKER_PREFIX),,empty)$(PREFIX_REST)$(filter -% _%,$(DOCKER_PREFIX)),)
$(error DOCKER_PREFIX may have only lower-case letters, digits, hyphens and underscores, and must start with a letter or digit)
endif
# The name of an end-to-end environment ends like this, so that of development must not.
ifneq ($(filter %_e2e,$(DOCKER_PREFIX)),)
$(error DOCKER_PREFIX must not end in _e2e, which is for the end-to-end environment)
endif
JOBS ?= 4
GOTESTFLAGS ?=
TERRAFORM ?= terraform

GO_VERSION := $(shell sed -n 's/^go //p' go.mod)
LINT_VERSION := $(shell cat .golangci-lint-version)
GOVULNCHECK_VERSION := v1.11.0

export DOCKER_PREFIX
# The development server has a fixed key, and accepts only one of the two.
unexport PLOTGRES_ENCRYPTION_KEY_FILE
export PLOTGRES_DEV_DB_PORT ?= 54329
export PLOTGRES_DEV_OIDC_PORT ?= 5556
export PLOTGRES_DEV_SAML_PORT ?= 5557
export PLOTGRES_DEV_POOLER_PORT ?= 54331
export PLOTGRES_DEV_PORT ?= 8080
export PLOTGRES_DEV_WEB_PORT ?= 5173
export PLOTGRES_PUBLIC_URL ?= http://localhost:$(PLOTGRES_DEV_WEB_PORT)
# The end-to-end environment. With DEV=1, the browser gets the web app from Vite.
DEV ?=
export E2E_DEV = $(if $(filter 1,$(DEV)),1)
export E2E_PROJECT = $(DOCKER_PREFIX)_e2e
export E2E_PORT ?= 8090
export E2E_WEB_PORT ?= 5183
export E2E_DB_PORT ?= 25439
export DEMO_PORT ?= 8091
export MEASURE_PORT ?= 8092
export BEFORE ?= ghcr.io/sealos/plotgres:latest
export AFTER ?= plotgres:dev
export E2E_OIDC_PORT ?= 5566
export E2E_SAML_PORT ?= 5567
# Below which path Plotgres is, for example /analytics. Without it, it is at the root of its host.
export E2E_PATH ?=
export E2E_URL = http://localhost:$(if $(E2E_DEV),$(E2E_WEB_PORT),$(E2E_PORT))$(E2E_PATH)
COMPOSE := docker compose --project-name "$(DOCKER_PREFIX)" --file compose.dev.yaml

# Use the host's Go if there is one, otherwise the official image. GO_DB can
# reach the development PostgreSQL, GO_SERVER can also be reached from the host.
ifneq ($(shell command -v go 2>/dev/null),)
GO := go
GO_SHELL := sh
GO_DB := go
GO_SERVER := PLOTGRES_LISTEN_ADDRESS=127.0.0.1:$(PLOTGRES_DEV_PORT) go
DEV_DB_HOST := 127.0.0.1:$(PLOTGRES_DEV_DB_PORT)
DEV_POOLER_HOST := 127.0.0.1:$(PLOTGRES_DEV_POOLER_PORT)
DEV_OIDC_HOST := localhost
DEV_SAML_HOST := localhost
else
GO_IMAGE := golang:$(GO_VERSION)-alpine
# The init process passes Ctrl-C to the whole process group, as a terminal does.
DOCKER_GO = docker run --rm --name "$(DOCKER_PREFIX)-$@" --init --env TINI_KILL_PROCESS_GROUP=1 \
	--volume "$(CURDIR):/src" --workdir /src \
	--volume "$(DOCKER_PREFIX)-go-mod:/go/pkg/mod" \
	--volume "$(DOCKER_PREFIX)-go-build:/root/.cache/go-build" \
	--env CGO_ENABLED=0
GO = $(DOCKER_GO) $(GO_IMAGE) go
GO_SHELL = $(DOCKER_GO) $(GO_IMAGE) sh
# Every PLOTGRES_ variable of the caller, except the two whose values are only
# valid on the host: the container has its own address and cannot see the file.
SERVER_ENV = PLOTGRES_DATABASE_URL PLOTGRES_ENCRYPTION_KEY $(filter-out PLOTGRES_LISTEN_ADDRESS PLOTGRES_ENCRYPTION_KEY_FILE, \
	$(filter PLOTGRES_%,$(.VARIABLES)))
GO_DB = $(DOCKER_GO) --network "$(DOCKER_PREFIX)_default" $(addprefix --env ,$(sort $(SERVER_ENV))) $(GO_IMAGE) go
GO_SERVER = $(subst $(GO_IMAGE),--publish 127.0.0.1:$(PLOTGRES_DEV_PORT):8080 $(GO_IMAGE),$(GO_DB))
DEV_DB_HOST := postgres:5432
DEV_POOLER_HOST := $(DOCKER_PREFIX)-pooler:6432
DEV_OIDC_HOST := oidc.localhost
DEV_SAML_HOST := saml.localhost
endif

DEV_DATABASE_URL := postgres://plotgres:plotgres@$(DEV_DB_HOST)/plotgres?sslmode=disable
export PLOTGRES_TEST_DATABASE_URL ?= $(DEV_DATABASE_URL)
export PLOTGRES_TEST_POOLER ?= $(DEV_POOLER_HOST)
export PLOTGRES_TEST_OIDC_ISSUER ?= http://$(DEV_OIDC_HOST):$(PLOTGRES_DEV_OIDC_PORT)/dex
export PLOTGRES_TEST_SAML_METADATA_URL ?= http://$(DEV_SAML_HOST):$(PLOTGRES_DEV_SAML_PORT)/api/saml/metadata

# Group the output of parallel jobs where make supports it (not on macOS).
PARALLEL := --no-print-directory -j$(JOBS) $(if $(filter output-sync,$(.FEATURES)),--output-sync=target)

WEB := cd web &&
WEB_DEPS := web/node_modules/.modules.yaml
E2E := cd e2e &&
E2E_DEPS := e2e/node_modules/.modules.yaml

$(WEB_DEPS) $(E2E_DEPS): %/node_modules/.modules.yaml: %/package.json %/pnpm-lock.yaml %/pnpm-workspace.yaml
	cd $* && pnpm install --frozen-lockfile
	@touch $@

NODE := cd node &&
NODE_DEPS := node/node_modules/.modules.yaml

$(NODE_DEPS): node/package.json $(wildcard node/packages/*/package.json) node/pnpm-lock.yaml node/pnpm-workspace.yaml
	$(NODE) pnpm install --frozen-lockfile
	@touch $@

SITE := cd website &&
SITE_DEPS := website/node_modules/.modules.yaml

$(SITE_DEPS): website/package.json website/pnpm-lock.yaml website/pnpm-workspace.yaml
	$(SITE) pnpm install --frozen-lockfile
	@touch $@

.PHONY: help
help: ## Show this list
	@awk -F ':.*## ' '/^[a-z0-9-]+:.*## / {printf "%-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: dev
dev: db-up $(WEB_DEPS) ## Start PostgreSQL, the server and the web app
	@echo "Open http://localhost:$(PLOTGRES_DEV_WEB_PORT)"
	@$(MAKE) --no-print-directory -j2 dev-server dev-web

.PHONY: dev-server
dev-server: export PLOTGRES_DATABASE_URL = $(DEV_DATABASE_URL)
# A fixed key is acceptable only because development data is disposable.
dev-server: export PLOTGRES_ENCRYPTION_KEY = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
dev-server:
	$(GO_SERVER) run ./cmd/plotgres

.PHONY: dev-web
dev-web: $(WEB_DEPS)
	$(WEB) pnpm dev

.PHONY: db-up
db-up: ## Start the development PostgreSQL
	@$(COMPOSE) up --detach --wait --quiet-pull postgres

.PHONY: oidc-up
oidc-up: ## Start an OpenID Connect server for tests
	@$(COMPOSE) up --detach --wait --quiet-pull oidc

.PHONY: saml-up
saml-up: ## Start a SAML provider for tests
	@eval "$$(scripts/saml-keys.sh)" && $(COMPOSE) up --detach --wait --quiet-pull saml

.PHONY: pooler-up
pooler-up: db-up ## Start a connection pooler in front of the development PostgreSQL, for tests
	@scripts/pooler.sh "$(DOCKER_PREFIX)-pooler" "$(DOCKER_PREFIX)_default" postgres:5432 plotgres "$(PLOTGRES_DEV_POOLER_PORT)"

.PHONY: db-down
db-down: ## Stop the development PostgreSQL, keeping its data
	@docker rm --force "$(DOCKER_PREFIX)-pooler" >/dev/null 2>&1 || true
	@$(COMPOSE) --profile oidc --profile saml down

.PHONY: clean
clean: ## Remove build output and the development containers, data and caches
	docker rm --force "$(DOCKER_PREFIX)-pooler" >/dev/null 2>&1 || true
	$(COMPOSE) --profile oidc --profile saml down --volumes
	scripts/e2e.sh --down
	docker volume rm --force "$(DOCKER_PREFIX)-go-mod" "$(DOCKER_PREFIX)-go-build" "$(DOCKER_PREFIX)-lint"
	rm -rf bin node/packages/*/lib web/dist web/demo/dist web/demo/generated website/dist website/.astro

.PHONY: check
check: db-up oidc-up saml-up $(WEB_DEPS) $(E2E_DEPS) ## Run every check, in parallel
	@$(MAKE) $(PARALLEL) lint-go test-unit test-integration lint-web typecheck-web test-web build-web lint-e2e check-node
	@echo "All checks passed."

# What must not change is in .oxfmtrc.json. A few long statements get their final form only in the second run.
.PHONY: format
format: $(WEB_DEPS) ## Format Go, TypeScript, JavaScript, CSS, JSON and YAML
	$(GO_SHELL) -c 'gofmt -w cmd internal go web/*.go web/src'
	@web/node_modules/.bin/oxfmt web node e2e website scripts >/dev/null
	web/node_modules/.bin/oxfmt web node e2e website scripts

.PHONY: lint-go
lint-go: ## Lint the Go code
	docker run --rm --name "$(DOCKER_PREFIX)-$@" --volume "$(CURDIR):/src:ro" --workdir /src \
		--volume "$(DOCKER_PREFIX)-lint:/root/.cache" \
		golangci/golangci-lint:v$(LINT_VERSION)-alpine sh -euc 'for module in . go go/examples; do (cd $$module && golangci-lint run); done'

.PHONY: test-unit
test-unit: ## Run the Go tests that need no database
	$(GO) test $(GOTESTFLAGS) ./...

.PHONY: test-integration
test-integration: pooler-up oidc-up saml-up ## Run all Go tests, with a real PostgreSQL and identity providers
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

VERSION ?= development
.PHONY: programs
programs: ## Build the archives of a release into bin/programs, with VERSION=v1.2.3
	rm -rf bin/programs
	scripts/build-programs.sh "$(VERSION)" bin/programs

# PROGRAMS are folders with programs that are built already.
.PHONY: packages
packages: ## Build the npm packages into bin/packages, each in a folder of its own, with VERSION=v1.2.3
	rm -rf bin/packages
	scripts/build-packages.sh "$(VERSION)" bin/packages $(PROGRAMS)

# TESTS are files in node/test. TEST_RUN_AS=webassembly tests the WebAssembly in place of the program. An empty TEST_PATH puts Plotgres at the root of the host, and not below /analytics.
.PHONY: test-packages
test-packages: ## Install the packages of `make packages` into a new folder, and test them with the common frameworks
	scripts/test-node.sh bin/packages $(TESTS)

.PHONY: test-packages-systems
test-packages-systems: ## Install the packages of `make packages` in containers, in all the ways that can go wrong
	scripts/test-node-systems.sh bin/packages

# TEST_POSTGRES is a version of PostgreSQL. It takes what is in the last commit.
.PHONY: test-go-package
test-go-package: ## Test the Go package, and fetch it like a release after `make build-web`
	scripts/test-go-package.sh

.PHONY: check-node
check-node: $(NODE_DEPS) ## Lint the npm packages, check their types and run the tests that need no server
	$(NODE) pnpm lint
	$(NODE) pnpm typecheck
	$(NODE) pnpm test

.PHONY: lint-chart
lint-chart: ## Lint the Helm chart (needs Helm)
	scripts/lint-chart.sh

.PHONY: test-chart
test-chart: image ## Test the Helm chart in a new kind cluster (needs Helm, kubectl and kind)
	scripts/test-chart.sh plotgres:dev

.PHONY: test-terraform
test-terraform: ## Test the Terraform module without a cluster (needs Terraform, or TERRAFORM=tofu)
	scripts/test-terraform.sh "$(TERRAFORM)"

.PHONY: smoke-test
smoke-test: image ## Test the container image against a fresh PostgreSQL
	scripts/smoke-test.sh plotgres:dev

.PHONY: test-update
test-update: image ## Update an installation with data from the last release to the container image
	docker pull --quiet ghcr.io/sealos/plotgres:latest
	node scripts/test-update.mjs ghcr.io/sealos/plotgres:latest plotgres:dev

.PHONY: import-examples
import-examples: ## Test the import with a real Metabase and Redash, and record their answers
	scripts/import-examples.sh

.PHONY: quick-start
quick-start: ## Follow the installation and the first steps of docs on clean machines, with the released image
	node e2e/quick-start/run.ts

# BEFORE and AFTER are images of the two versions, and MEASURE_PORT is the first of three ports.
.PHONY: measure
measure: $(E2E_DEPS) ## Compare how two versions do with a large library and many people
	node e2e/measure/run.ts

.PHONY: measure-browser
measure-browser: export PARTS ?= routes board filter
measure-browser: export REPEATS ?= 3
measure-browser: $(E2E_DEPS) ## Compare how two versions do in the browser, with a dashboard of 24 cards
	node e2e/measure/run.ts

# See docs/benchmarks.md for SET, MACHINE, ROUNDS, TRIAL, BEFORE, AFTER and BENCHMARK_PORT.
.PHONY: benchmark
benchmark: test-benchmark ## Measure what Plotgres needs, beside its last release or, with SET=products, beside others
	node e2e/benchmark/run.ts

.PHONY: test-checks
test-checks: ## Test which checks run for a change, and how tests are shared out among machines
	node --test --test-reporter=dot scripts/checks/*.test.mjs

.PHONY: test-benchmark
test-benchmark: ## Test how the benchmark judges and publishes numbers
	node --test e2e/benchmark/*.test.ts

# What fails and what is only reported: see scripts/scan.sh.
.PHONY: scan-go
scan-go: ## Look for known vulnerabilities in the Go code
	@scripts/scan.sh go $(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

.PHONY: scan-packages
scan-packages: ## Look for known vulnerabilities in the packages of web, website, e2e and node
	@scripts/scan.sh packages

SCAN_IMAGE ?= plotgres:dev
.PHONY: scan-image
scan-image: ## Look for known vulnerabilities in plotgres:dev, or in SCAN_IMAGE
	@scripts/scan.sh image "$(SCAN_IMAGE)"

.PHONY: demo
demo: $(WEB_DEPS) ## Build the demo that runs in a browser, which `make site` then includes
	@mkdir -p bin
	$(GO_SHELL) scripts/build-demo-server.sh
	$(WEB) pnpm build:demo
	node website/scripts/demo-pictures.ts

.PHONY: demo-test
demo-test: $(E2E_DEPS) ## Test the demo in the website that was built last
	$(E2E) pnpm test:demo $(ARGS)

.PHONY: demo-up
demo-up: ## Show the website that was built last, with the demo, on port DEMO_PORT
	node e2e/demo/server.ts

.PHONY: site
site: $(SITE_DEPS) ## Build the public website into website/dist
	$(SITE) pnpm build
	@cp -R docs/images website/dist/images # For the README, which needs an address that stays.
	@if [ -d web/demo/dist ]; then cp -R web/demo/dist website/dist/demo; else echo "Without the demo: run make demo first to include it."; fi

.PHONY: site-images
site-images: $(SITE_DEPS) ## Take the pictures of the website and the guides from SITE_IMAGE, or from an image of this code
	$(if $(SITE_IMAGE),,docker build --quiet --tag $(DOCKER_PREFIX)-site-images .)
	scripts/website-images.sh $(or $(SITE_IMAGE),$(DOCKER_PREFIX)-site-images)

.PHONY: chart-examples
chart-examples: $(SITE_DEPS) ## Copy the SQL of docs/examples/charts into docs/chart-examples.md
	$(SITE) node scripts/chart-examples.ts

.PHONY: site-check
site-check: site ## Build the public website and check its links, requests and examples
	$(SITE) pnpm check

.PHONY: site-dev
site-dev: $(SITE_DEPS) ## Show the public website while you change it
	$(SITE) pnpm dev

.PHONY: e2e-up
e2e-up: $(E2E_DEPS) $(if $(E2E_DEV),$(WEB_DEPS)) ## Run Plotgres with sample data and accounts until Ctrl-C
	@scripts/e2e.sh

.PHONY: e2e
e2e: $(E2E_DEPS) $(if $(E2E_DEV),$(WEB_DEPS)) ## Run the end-to-end tests in a new environment
	@scripts/e2e.sh $(MAKE) --no-print-directory e2e-test

.PHONY: e2e-ui
e2e-ui: ## The same, in the interactive test runner
	@$(MAKE) --no-print-directory e2e ARGS='--ui $(ARGS)'

.PHONY: e2e-test
e2e-test: $(E2E_DEPS) ## Run the end-to-end tests against a running e2e-up
	@rm -rf "e2e/test-results/$(DOCKER_PREFIX)"
	$(E2E) pnpm test $(ARGS)

.PHONY: e2e-down
e2e-down: ## Remove an end-to-end environment that was killed
	@scripts/e2e.sh --down

.PHONY: lint-e2e
lint-e2e: $(E2E_DEPS) ## Lint the end-to-end tests and check their types
	$(E2E) pnpm lint
	$(E2E) pnpm typecheck
