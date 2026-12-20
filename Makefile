# Ol1n Pass — build, test, sync and deploy. Paths and names follow docs/CONTRACTS.md.
.DEFAULT_GOAL := help

OLIN_NOW ?= ../ol1n.now
IMAGE    ?= pass-api
TAG      ?= latest
GOFLAGS  ?= -trimpath
export CGO_ENABLED = 0

.PHONY: help test test-go test-flutter build check-catalog sync-catalog sync-site docker deploy-pass-api clean

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'

test: test-go test-flutter ## Go + Flutter tests

test-go: ## go test ./...
	go test ./...

test-flutter: ## flutter test in ol1n_pass/
	cd ol1n_pass && flutter test

build: ## Static Go binaries → bin/
	mkdir -p bin
	go build $(GOFLAGS) -ldflags='-s -w' -o bin/pass-api ./cmd/pass-api
	go build $(GOFLAGS) -ldflags='-s -w' -o bin/passctl ./cmd/passctl

check-catalog: ## Validate catalog/apps.json (schema, unique slugs, value total)
	go run ./cmd/passctl catalog check

sync-catalog: ## Copy catalog/apps.json to the package asset and the embedded Go default
	cp catalog/apps.json ol1n_pass/assets/apps.json
	cp catalog/apps.json internal/catalog/default_apps.json

sync-site: ## Copy site/ + catalog into the ol1n.now checkout ($(OLIN_NOW)); commit + deploy there
	@test -d "$(OLIN_NOW)/pages" || { echo "ol1n.now checkout not found at $(OLIN_NOW) (set OLIN_NOW=…)"; exit 1; }
	mkdir -p "$(OLIN_NOW)/static" "$(OLIN_NOW)/assets/css"
	cp site/pass.html    "$(OLIN_NOW)/pages/pass.html"
	cp site/pass.en.html "$(OLIN_NOW)/pages/pass.en.html"
	for l in de es pt-BR vi uk ja; do cp site/pass.$$l.html "$(OLIN_NOW)/pages/pass.$$l.html"; done
	cp site/pass.css     "$(OLIN_NOW)/assets/css/pass.css"
	cp catalog/apps.json "$(OLIN_NOW)/static/pass.json"
	@echo "synced → $(OLIN_NOW); now: cd $(OLIN_NOW) && for l in en de es pt-BR vi uk ja; do python3 scripts/check-page-translation.py pages/pass.html pages/pass.$$l.html; done && make build"

docker: ## Build the pass-api image locally (smoke test; JODA builds its own)
	docker build --platform linux/amd64 -t $(IMAGE):$(TAG) -f deploy/Dockerfile .

deploy-pass-api: ## Pull the repo on JODA, rebuild and restart pass-api there (ssh alias `joda`)
	ssh joda 'cd ~/deploy/pass-api && git -C src pull --ff-only && docker compose up -d --build && docker compose ps'

clean: ## Remove build output
	rm -rf bin
