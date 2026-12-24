.PHONY: help start stop restart restart-dcrd restart-dcrwallet restart-dcrlnd restart-brclientd restart-dcrdex restart-dashboard restart-tor logs logs-dcrd logs-dcrwallet logs-dcrlnd logs-brclientd logs-dcrdex logs-dashboard logs-tor build deploy deploy-dashboard push push-dcrd push-dcrwallet push-dcrlnd push-brclientd push-dcrdex push-dashboard push-tor login clean clean-dcrd clean-dcrwallet clean-build status shell-dcrd shell-dcrwallet shell-dcrlnd shell-brclientd shell-dcrdex shell-dashboard backup backup-wallet backup-certs restore restore-wallet

# Force bash shell for bash-specific syntax (needed for clean target)
SHELL := /bin/bash

# Load environment variables from .env file if it exists
ifneq (,$(wildcard .env))
    include .env
    export
endif

# Default RPC credentials (override with env vars)
DCRD_RPC_USER ?= decred
DCRD_RPC_PASS ?= decredpass
DCRWALLET_RPC_USER ?= dcrwallet
DCRWALLET_RPC_PASS ?= dcrwalletpass

help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

init-volumes: ## Initialize volume directories with correct permissions
	@echo "Initializing volume directories..."
	@for v in app-data dcrlnd-data brclientd-data dcrdex-data tor-data dashboard-data; do \
		docker volume create dcrpulse_$$v >/dev/null 2>&1 || true; \
	done
	@docker run --rm \
		-v dcrpulse_app-data:/v/app-data \
		-v dcrpulse_dcrlnd-data:/v/dcrlnd-data \
		-v dcrpulse_brclientd-data:/v/brclientd-data \
		-v dcrpulse_dcrdex-data:/v/dcrdex-data \
		-v dcrpulse_tor-data:/v/tor-data \
		-v dcrpulse_dashboard-data:/v/dashboard-data \
		alpine sh -c "mkdir -p /v/app-data/dcrd /v/app-data/dcrwallet && chown -R 1000:1000 /v"
	@echo "✓ Volumes initialized"

start: init-volumes ## Start all services (dcrd + dcrwallet + dashboard)
	@echo "Starting dcrpulse stack..."
	docker compose up -d
	@echo "Services started! Dashboard will be available at http://localhost:8080"
	@echo "Note: dcrd needs to sync the blockchain on first run (may take several hours)"

stop: ## Stop all services
	@echo "Stopping all services..."
	docker compose down

restart: ## Restart all services
	@echo "Restarting all services..."
	docker compose restart

restart-dcrd: ## Restart only dcrd
	docker compose restart dcrd

restart-dcrwallet: ## Restart only dcrwallet
	docker compose restart dcrwallet

restart-dcrlnd: ## Restart only dcrlnd
	docker compose restart dcrlnd

restart-brclientd: ## Restart only brclientd
	docker compose restart brclientd

restart-dcrdex: ## Restart only dcrdex
	docker compose restart dcrdex

restart-dashboard: ## Restart only dashboard
	docker compose restart dashboard

restart-tor: ## Restart only tor
	docker compose restart tor

logs: ## View logs from all services
	docker compose logs -f

logs-dcrd: ## View dcrd logs
	docker compose logs -f dcrd

logs-dashboard: ## View dashboard logs
	docker compose logs -f dashboard

logs-dcrlnd: ## View dcrlnd logs
	docker compose logs -f dcrlnd

logs-brclientd: ## View brclientd logs
	docker compose logs -f brclientd

logs-dcrdex: ## View dcrdex logs
	docker compose logs -f dcrdex

logs-tor: ## View tor logs
	docker compose logs -f tor

build: ## Build/rebuild all images
	@echo "Building images..."
	docker compose build --no-cache

deploy: ## Rebuild + recreate ONE service without touching deps (usage: make deploy SVC=dashboard)
	@if [ -z "$(SVC)" ]; then echo "Usage: make deploy SVC=<service>"; exit 1; fi
	docker compose build $(SVC)
	docker compose up -d --no-deps $(SVC)

deploy-dashboard: ## Rebuild + recreate only the dashboard (daemons keep running)
	@$(MAKE) deploy SVC=dashboard

login: ## Login to GitHub Container Registry (ghcr.io)
	@echo "=== GitHub Container Registry Authentication ==="
	@echo ""
	@echo "You need a Personal Access Token (PAT) with 'write:packages' and 'read:packages' scopes"
	@echo "Create one at: https://github.com/settings/tokens/new"
	@echo ""
	@echo "Select these scopes:"
	@echo "  ✓ write:packages"
	@echo "  ✓ read:packages"
	@echo "  ✓ delete:packages (optional)"
	@echo ""
	@read -p "GitHub username: " username; \
	echo ""; \
	echo "Paste your Personal Access Token (PAT) when prompted:"; \
	docker login ghcr.io -u $$username
	@echo ""
	@echo "✓ Login successful! You can now run 'make push'"

push: ## Push all images to GitHub Container Registry
	@echo "Pushing images to ghcr.io/karamble..."
	docker compose push

push-dcrd: ## Push only dcrd image
	@echo "Pushing dcrd image..."
	docker compose push dcrd

push-dcrwallet: ## Push only dcrwallet image
	@echo "Pushing dcrwallet image..."
	docker compose push dcrwallet

push-dashboard: ## Push only dashboard image
	@echo "Pushing dashboard image..."
	docker compose push dashboard

push-dcrlnd: ## Push only dcrlnd image
	@echo "Pushing dcrlnd image..."
	docker compose push dcrlnd

push-brclientd: ## Push only brclientd image
	@echo "Pushing brclientd image..."
	docker compose push brclientd

push-dcrdex: ## Push only dcrdex image
	@echo "Pushing dcrdex image..."
	docker compose push dcrdex

push-tor: ## Push only tor image
	@echo "Pushing tor image..."
	docker compose push tor

status: ## Show status of all services
	@echo "=== Service Status ==="
	docker compose ps
	@echo ""
	@echo "=== dcrd Info ==="
	@docker exec dcrpulse-dcrd dcrctl \
		--rpcuser=$(DCRD_RPC_USER) \
		--rpcpass=$(DCRD_RPC_PASS) \
		--rpcserver=127.0.0.1:9109 \
		--rpccert=/app-data/dcrd/rpc.cert \
		getinfo 2>/dev/null || echo "dcrd not ready yet..."

clean: ## Stop and remove all containers, networks, and volumes (WARNING: deletes ALL data!)
	@echo "WARNING: This will delete ALL blockchain and wallet data!"
	@read -p "Are you sure? [y/N] " -n 1 -r; \
	echo; \
	if [[ $$REPLY =~ ^[Yy]$$ ]]; then \
		docker compose down -v; \
		echo "Cleaned up!"; \
	fi

clean-dcrd: ## Remove only dcrd blockchain data (WARNING: will need to resync!)
	@echo "WARNING: This will delete dcrd blockchain data!"
	@read -p "Are you sure? [y/N] " -n 1 -r; \
	echo; \
	if [[ $$REPLY =~ ^[Yy]$$ ]]; then \
		docker compose stop dcrd; \
		docker run --rm \
			-v dcrpulse_app-data:/app-data \
			alpine sh -c "rm -rf /app-data/dcrd/*"; \
		docker compose up -d --no-deps dcrd; \
		echo "dcrd data cleaned! Blockchain will resync from scratch."; \
	fi

clean-dcrwallet: ## Remove only dcrwallet data (WARNING: deletes wallet!)
	@echo "WARNING: This will delete your wallet data!"
	@echo "Make sure you have your seed phrase backed up!"
	@read -p "Are you sure? [y/N] " -n 1 -r; \
	echo; \
	if [[ $$REPLY =~ ^[Yy]$$ ]]; then \
		docker compose stop dcrwallet dashboard; \
		docker run --rm \
			-v dcrpulse_app-data:/app-data \
			alpine sh -c "rm -rf /app-data/dcrwallet/*"; \
		docker compose up -d --no-deps dcrwallet dashboard; \
		echo "Wallet data cleaned! You can create a new wallet via the web interface."; \
	fi

clean-build: ## Clean all build artifacts (node_modules, dist, Go cache, Docker build cache)
	@echo "Cleaning build artifacts..."
	@echo "→ Removing frontend build artifacts..."
	@rm -rf dashboard/web/node_modules dashboard/web/dist dashboard/web/.vite
	@echo "→ Removing backend build artifacts..."
	@rm -rf dashboard/cmd/dcrpulse/web/dist
	@cd dashboard && go clean -cache -modcache -testcache 2>/dev/null || true
	@echo "→ Pruning Docker build cache..."
	@docker builder prune -f
	@echo "Build artifacts cleaned!"
	@echo "Run 'make build' to rebuild all services"

shell-dcrd: ## Open shell in dcrd container
	docker exec -it dcrpulse-dcrd /bin/sh

shell-dashboard: ## Open shell in dashboard container
	docker exec -it dcrpulse-dashboard /bin/sh

shell-dcrlnd: ## Open shell in dcrlnd container
	docker exec -it dcrpulse-dcrlnd /bin/sh

shell-brclientd: ## Open shell in brclientd container
	docker exec -it dcrpulse-brclientd /bin/sh

shell-dcrdex: ## Open shell in dcrdex container
	docker exec -it dcrpulse-dcrdex /bin/sh

dcrctl: ## Run dcrctl command for dcrd (usage: make dcrctl CMD="getblockcount")
	@docker exec dcrpulse-dcrd dcrctl \
		--rpcuser=$(DCRD_RPC_USER) \
		--rpcpass=$(DCRD_RPC_PASS) \
		--rpcserver=127.0.0.1:9109 \
		--rpccert=/app-data/dcrd/rpc.cert \
		$(CMD)

dcrctl-wallet: ## Run dcrctl wallet command (usage: make dcrctl-wallet CMD="getbalance")
	@docker exec dcrpulse-dcrwallet dcrctl \
		--wallet \
		--rpcuser=$(DCRWALLET_RPC_USER) \
		--rpcpass=$(DCRWALLET_RPC_PASS) \
		--rpcserver=127.0.0.1:9110 \
		--rpccert=/app-data/dcrd/rpc.cert \
		$(CMD)

sync-status: ## Check blockchain sync status
	@echo "=== Blockchain Sync Status ==="
	@docker exec dcrpulse-dcrd dcrctl \
		--rpcuser=$(DCRD_RPC_USER) \
		--rpcpass=$(DCRD_RPC_PASS) \
		--rpcserver=127.0.0.1:9109 \
		--rpccert=/app-data/dcrd/rpc.cert \
		getblockchaininfo 2>/dev/null || echo "dcrd not ready yet..."

peers: ## Show connected peers
	@echo "=== Connected Peers ==="
	@docker exec dcrpulse-dcrd dcrctl \
		--rpcuser=$(DCRD_RPC_USER) \
		--rpcpass=$(DCRD_RPC_PASS) \
		--rpcserver=127.0.0.1:9109 \
		--rpccert=/app-data/dcrd/rpc.cert \
		getpeerinfo 2>/dev/null | grep -E '"addr"|"id"' || echo "dcrd not ready yet..."

backup: ## Backup all app data
	@echo "Creating backup of all app data..."
	@mkdir -p backups
	docker run --rm \
		-v dcrpulse_app-data:/v/app-data:ro \
		-v dcrpulse_dcrlnd-data:/v/dcrlnd-data:ro \
		-v dcrpulse_brclientd-data:/v/brclientd-data:ro \
		-v dcrpulse_dcrdex-data:/v/dcrdex-data:ro \
		-v dcrpulse_tor-data:/v/tor-data:ro \
		-v dcrpulse_dashboard-data:/v/dashboard-data:ro \
		-v $(CURDIR)/backups:/backup \
		alpine tar czf /backup/app-data-backup-$$(date +%Y%m%d-%H%M%S).tar.gz -C /v \
			app-data dcrlnd-data brclientd-data dcrdex-data tor-data dashboard-data
	@echo "Backup created in backups/"

backup-wallet: ## Backup wallet data only
	@echo "Creating backup of wallet data..."
	@mkdir -p backups
	docker run --rm \
		-v dcrpulse_app-data:/app-data \
		-v $(PWD)/backups:/backup \
		alpine tar czf /backup/wallet-backup-$$(date +%Y%m%d-%H%M%S).tar.gz -C /app-data/dcrwallet .
	@echo "Wallet backup created in backups/"

backup-certs: ## Backup certificates only
	@echo "Creating backup of certificates..."
	@mkdir -p backups
	docker run --rm \
		-v dcrpulse_app-data:/app-data \
		-v $(PWD)/backups:/backup \
		alpine tar czf /backup/certs-backup-$$(date +%Y%m%d-%H%M%S).tar.gz -C /app-data/dcrd rpc.cert rpc.key
	@echo "Certificates backup created in backups/"

# resolve_backup sets f to the one archive BACKUP names once tar has read it to
# the end, and stops before anything is changed otherwise: a pattern matching
# several archives or a missing or broken file would leave the volume empty.
resolve_backup = n=0; for x in $(BACKUP); do n=$$((n+1)); f="$$x"; done; \
	if [ "$$n" -ne 1 ] || [ ! -f "$$f" ]; then \
		echo "BACKUP must name exactly one existing archive, e.g. BACKUP=backups/app-data-backup-YYYYMMDD-HHMMSS.tar.gz"; \
		exit 1; \
	fi; \
	if ! tar -tzf "$$f" > /dev/null; then \
		echo "$$f is not a complete .tar.gz archive; nothing was changed."; \
		exit 1; \
	fi

restore: ## Restore all app data from backup (usage: make restore BACKUP=backups/app-data-backup-xxx.tar.gz)
	@$(resolve_backup); \
	echo "Restoring from $$f ($$(du -h "$$f" | cut -f1))..."; \
	echo "WARNING: This will overwrite ALL app data!"; \
	read -p "Are you sure? [y/N] " -n 1 -r; \
	echo; \
	if [[ $$REPLY =~ ^[Yy]$$ ]]; then \
		docker compose down; \
		docker run --rm \
			-v dcrpulse_app-data:/v/app-data \
			-v dcrpulse_dcrlnd-data:/v/dcrlnd-data \
			-v dcrpulse_brclientd-data:/v/brclientd-data \
			-v dcrpulse_dcrdex-data:/v/dcrdex-data \
			-v dcrpulse_tor-data:/v/tor-data \
			-v dcrpulse_dashboard-data:/v/dashboard-data \
			-v "$$(cd "$$(dirname "$$f")" && pwd)":/backup:ro \
			-e ARCHIVE="/backup/$$(basename "$$f")" \
			alpine sh -c 'if tar -tzf "$$ARCHIVE" | grep -Eq "^(\./)?(app-data|dcrlnd-data|brclientd-data|dcrdex-data|tor-data|dashboard-data)(/|$$)"; then \
				for d in app-data dcrlnd-data brclientd-data dcrdex-data tor-data dashboard-data; do \
					find "/v/$$d" -mindepth 1 -maxdepth 1 -exec rm -rf {} +; \
				done && tar xzf "$$ARCHIVE" -C /v; \
			else \
				find /v/app-data -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar xzf "$$ARCHIVE" -C /v/app-data; \
			fi'; \
		docker compose up -d; \
		echo "Restored!"; \
	fi

restore-wallet: ## Restore wallet data from backup (usage: make restore-wallet BACKUP=backups/wallet-backup-xxx.tar.gz)
	@$(resolve_backup); \
	echo "Restoring wallet from $$f ($$(du -h "$$f" | cut -f1))..."; \
	echo "WARNING: This will overwrite existing wallet data!"; \
	read -p "Are you sure? [y/N] " -n 1 -r; \
	echo; \
	if [[ $$REPLY =~ ^[Yy]$$ ]]; then \
		docker compose stop dcrwallet; \
		docker run --rm \
			-v dcrpulse_app-data:/app-data \
			-v "$$(cd "$$(dirname "$$f")" && pwd)":/backup:ro \
			-e ARCHIVE="/backup/$$(basename "$$f")" \
			alpine sh -c 'rm -rf /app-data/dcrwallet/* && tar xzf "$$ARCHIVE" -C /app-data/dcrwallet'; \
		docker compose up -d --no-deps dcrwallet; \
		echo "Wallet restored!"; \
	fi

setup: ## Initial setup (copy env.example to .env)
	@if [ ! -f .env ]; then \
		cp env.example .env; \
		echo "Created .env file. Please edit it with your RPC credentials!"; \
		echo "Then run: make start"; \
	else \
		echo ".env file already exists"; \
	fi

update: ## Update all services to latest
	@echo "Rebuilding all services..."
	docker compose build --no-cache
	@echo "Updated! Run 'make restart' to apply changes"

update-dcrd: ## Update dcrd to latest from source
	@echo "Rebuilding dcrd from latest source..."
	docker compose build --no-cache dcrd
	docker compose up -d --no-deps dcrd
	@echo "dcrd updated!"

build-dcrd: ## Build dcrd (usage: make build-dcrd VERSION=release-v2.0.6)
	@if [ -n "$(VERSION)" ]; then \
		echo "Building dcrd $(VERSION)..."; \
		DCRD_VERSION=$(VERSION) docker compose build --no-cache dcrd; \
	else \
		echo "Building dcrd from master..."; \
		docker compose build dcrd; \
	fi

dev-backend: ## Run backend in development mode (outside Docker)
	cd dashboard && go run ./cmd/dcrpulse

dev-frontend: ## Run frontend in development mode (outside Docker)
	cd dashboard/web && npm run dev

install-frontend: ## Install frontend dependencies
	cd dashboard/web && npm install

install-backend: ## Install backend dependencies
	cd dashboard && go mod download

# Wallet-specific commands

logs-dcrwallet: ## View dcrwallet logs
	docker compose logs -f dcrwallet

shell-dcrwallet: ## Open shell in dcrwallet container
	docker exec -it dcrpulse-dcrwallet /bin/sh

wallet-info: ## Get wallet info
	@docker exec dcrpulse-dcrwallet dcrctl \
		--wallet \
		--rpcuser=$(DCRWALLET_RPC_USER) \
		--rpcpass=$(DCRWALLET_RPC_PASS) \
		--rpcserver=127.0.0.1:9110 \
		--rpccert=/app-data/dcrd/rpc.cert \
		walletinfo 2>/dev/null || echo "dcrwallet not ready yet..."

wallet-balance: ## Get wallet balance
	@docker exec dcrpulse-dcrwallet dcrctl \
		--wallet \
		--rpcuser=$(DCRWALLET_RPC_USER) \
		--rpcpass=$(DCRWALLET_RPC_PASS) \
		--rpcserver=127.0.0.1:9110 \
		--rpccert=/app-data/dcrd/rpc.cert \
		getbalance 2>/dev/null || echo "dcrwallet not ready yet..."
