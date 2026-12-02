BINARY ?= vigir
DATA_DIR ?= ./data
LISTEN ?= :8080
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all web-deps web build dev test lint docker clean

all: build

web-deps:
	cd web && (npm ci || npm install)

web: web-deps
	cd web && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) .

dev:
	@echo "Starting backend on $(LISTEN) and Vite dev server on :5173..."
	@(go run . serve --data-dir $(DATA_DIR) --listen $(LISTEN) & cd web && npm run dev)

test:
	go test -race -v ./...

lint:
	go vet ./...
	cd web && npx tsc --noEmit

docker:
	docker build -t vigir:latest .

clean:
	rm -f $(BINARY)
	rm -rf web/dist/*
	touch web/dist/.gitkeep
