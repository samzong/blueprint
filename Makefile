GO              ?= go
OUT_DIR         := ./bin
BINDIR          ?= $(if $(GOBIN),$(GOBIN),$(or $(GOPATH),$(HOME)/go)/bin)
COMPLETIONS_DIR ?= $(HOME)/.zsh/completions
VERSION         ?=
LDFLAGS         := -s -w $(if $(VERSION),-X github.com/samzong/blueprint/internal/version.Version=$(VERSION),)
GO_PATHS        := embed.go cmd internal presets e2e

BOLD  := \033[1m
CYAN  := \033[36m
GREEN := \033[32m
RESET := \033[0m

.DEFAULT_GOAL := help

# ── Build ────────────────────────────────────────────────────────────────────

.PHONY: build

build: ## Build static blueprint binary into ./bin
	@mkdir -p $(OUT_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT_DIR)/blueprint ./cmd/blueprint
	@ln -sfn blueprint $(OUT_DIR)/bp
	@printf '\n$(GREEN)  ✓ built $(CYAN)$(OUT_DIR)/blueprint$(RESET) (alias $(CYAN)$(OUT_DIR)/bp$(RESET))\n\n'

# ── Quality ──────────────────────────────────────────────────────────────────

.PHONY: check test test-race vet fmt fmt-check

check: ## Full quality gate — fmt-check, vet, race tests, static tests, build
	@printf '\n$(BOLD)[1/5] Checking format$(RESET)\n'
	@$(MAKE) --no-print-directory fmt-check
	@printf '\n$(BOLD)[2/5] Running go vet$(RESET)\n'
	$(GO) vet ./...
	@printf '\n$(BOLD)[3/5] Running tests with race detector$(RESET)\n'
	$(GO) test -race ./...
	@printf '\n$(BOLD)[4/5] Running static CGO_ENABLED=0 tests$(RESET)\n'
	CGO_ENABLED=0 $(GO) test ./...
	@printf '\n$(BOLD)[5/5] Building static binary$(RESET)\n'
	@$(MAKE) --no-print-directory build
	$(OUT_DIR)/blueprint --version
	@printf '\n$(GREEN)  ✓ All checks passed$(RESET)\n\n'

test: ## Run static CGO_ENABLED=0 tests
	CGO_ENABLED=0 $(GO) test ./...

test-race: ## Run tests with race detector
	$(GO) test -race ./...

vet: ## Run go vet
	$(GO) vet ./...

fmt: ## Format Go code
	gofmt -w $(GO_PATHS)

fmt-check: ## Fail if any Go file needs gofmt
	@out="$$(gofmt -l $(GO_PATHS))"; \
	if [ -n "$$out" ]; then \
		printf '$(BOLD)gofmt violations:$(RESET)\n%s\n' "$$out"; \
		exit 1; \
	fi

# ── Install ──────────────────────────────────────────────────────────────────

.PHONY: install install-skill uninstall

install: build ## Install blueprint and bp into BINDIR
	@mkdir -p "$(BINDIR)"
	@install -m 755 $(OUT_DIR)/blueprint "$(BINDIR)/blueprint"
	@ln -sfn blueprint "$(BINDIR)/bp"
	@printf '\n$(GREEN)  ✓ installed $(CYAN)$(BINDIR)/blueprint$(RESET) and $(CYAN)$(BINDIR)/bp$(RESET)\n'
	@if [ -d "$(COMPLETIONS_DIR)" ]; then \
		"$(BINDIR)/blueprint" completion zsh > "$(COMPLETIONS_DIR)/_blueprint"; \
		printf '$(GREEN)  ✓ updated $(CYAN)$(COMPLETIONS_DIR)/_blueprint$(RESET)\n'; \
	fi
	@printf '\n'

install-skill: build ## Install embedded Agent Skill for detected coding agents
	$(OUT_DIR)/blueprint skill install --yes

uninstall: ## Remove installed blueprint and bp from BINDIR
	@rm -f "$(BINDIR)/blueprint"
	@if [ -L "$(BINDIR)/bp" ] && [ "$$(readlink "$(BINDIR)/bp")" = "blueprint" ]; then \
		rm -f "$(BINDIR)/bp"; \
	fi
	@rm -f "$(COMPLETIONS_DIR)/_blueprint"
	@printf '\n$(GREEN)  ✓ removed $(CYAN)$(BINDIR)/blueprint$(RESET)\n\n'

# ── Maintenance ──────────────────────────────────────────────────────────────

.PHONY: tidy clean

tidy: ## Tidy go.mod and go.sum
	$(GO) mod tidy

clean: ## Remove build artifacts
	rm -rf $(OUT_DIR)

# ── Help ─────────────────────────────────────────────────────────────────────

.PHONY: help

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "; printf "\n$(BOLD)blueprint$(RESET) — validate, preview, build, and publish static web Artifacts\n"} \
		/^# ── / {n = $$0; gsub(/(^# ── | (─)+$$)/, "", n); printf "\n$(BOLD)%s$(RESET)\n", n} \
		/^[a-zA-Z0-9_-]+:.*## / {printf "  $(CYAN)make %-15s$(RESET) %s\n", $$1, $$2} \
		END {printf "\n"}' $(MAKEFILE_LIST)
