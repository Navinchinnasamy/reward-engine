# Reward Engine build helpers. Run `make help`.
APP      := rewardengine
VERSION  ?= 1.0.0
LDFLAGS  := -s -w -X rewardengine/internal/app.Version=$(VERSION)
DIST     := dist
IMAGE    ?= reward-engine
REGISTRY ?=

.PHONY: help ui test test-go test-ui test-it build run-lite run-full cross loadtest docker docker-web clean

help:            ## list targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

ui:              ## build the dashboard and embed it in the Go binary
	cd web && npm ci && npm run build
	rm -rf ./internal/web/dist
	cp -r ./web/dist ./internal/web/dist

test: test-go test-ui ## all unit tests

test-go:         ## Go unit tests (no services needed)
	go vet ./... && go test ./...

test-ui:         ## dashboard unit tests
	cd web && npm test

test-it:         ## two-instance test on MySQL + Redis (set IT_DB_DSN first, see docs/OPERATIONS.md)
	go test ./internal/app/ -run Integration -v -count=1

build:           ## build for this machine into dist/
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP) ./cmd/rewardengine

run-lite: build  ## run with SQLite and no Redis (laptop demo)
	$(DIST)/$(APP) -config configs/lite.yaml

run-full: build  ## run with MySQL + Redis using configs/mysql.yaml
	$(DIST)/$(APP) -config configs/mysql.yaml

cross:           ## binaries for Ubuntu (amd64/arm64) and macOS (Intel/Apple silicon)
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-linux-amd64  ./cmd/rewardengine
	CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-linux-arm64  ./cmd/rewardengine
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-darwin-amd64 ./cmd/rewardengine
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-darwin-arm64 ./cmd/rewardengine

loadtest:        ## build the load generator
	CGO_ENABLED=0 go build -trimpath -o $(DIST)/loadtest ./cmd/loadtest

docker:          ## API image (dashboard embedded)
	docker build -f deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t $(REGISTRY)$(IMAGE):$(VERSION) .

docker-web:      ## Nginx image that serves the dashboard and proxies /api
	docker build -f deploy/docker/Dockerfile.web -t $(REGISTRY)$(IMAGE)-web:$(VERSION) .

clean:           ## remove build output
	rm -rf ./dist ./web/dist
