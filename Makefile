VERSION ?= v0.1.11
GO_PACKAGES := ./cmd/... ./internal/... ./web
LINUX_DIR := dist/netconfighub-$(VERSION)-linux-amd64

.PHONY: test web-deps lint build-web build-linux release-bundle docker-build verify e2e

test:
	go test $(GO_PACKAGES)
	go vet $(GO_PACKAGES)

web-deps:
	cd web && npm ci --prefer-offline --no-audit

lint: web-deps
	cd web && npm run lint

e2e: build-web
	cd web && NCH_E2E_EMBEDDED=1 npm run test:e2e

build-web: web-deps
	cd web && npm run build

build-linux: build-web
	mkdir -p "$(LINUX_DIR)"
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
		-buildvcs=false -trimpath -ldflags="-s -w -X main.version=$(VERSION)" \
		-o "$(LINUX_DIR)/netconfighub" ./cmd/api

release-bundle:
	VERSION="$(VERSION)" ./scripts/package-release.sh

docker-build:
	docker build --build-arg VERSION=$(VERSION) \
		-t netconfighub:$(VERSION:v%=%) \
		-t netconfighub:latest .

verify: test lint e2e
