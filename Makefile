VERSION ?= v0.1.10

.PHONY: test lint build-web build-linux release-bundle docker-build verify e2e

test:
	go test ./...
	go vet ./...

lint:
	cd web && npm run lint

e2e:
	cd web && npx playwright test

build-web:
	cd web && npm ci && npm run build

build-linux: build-web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
		-buildvcs=false -trimpath -ldflags="-s -w -X main.version=$(VERSION)" \
		-o dist/netconfighub-$(VERSION)-linux-amd64 ./cmd/api

release-bundle:
	VERSION=$(VERSION) ./scripts/package-release.sh

docker-build:
	docker build --build-arg VERSION=$(VERSION) \
		-t qing1205/netconfighub:$(VERSION:v%=%) \
		-t qing1205/netconfighub:latest .

verify: test lint build-web e2e
