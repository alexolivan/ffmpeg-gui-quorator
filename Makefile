SHELL := /bin/bash

VERSION ?= 0.1.0
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
BUILD_DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X github.com/alexolivan/ffmpeg-gui-quorator/internal/version.Commit=$(COMMIT) \
	-X github.com/alexolivan/ffmpeg-gui-quorator/internal/version.BuildDate=$(BUILD_DATE)

DAEMON_BIN := build/bin/ffmpeg-gui-quorator
WAILS_BIN := $(shell command -v wails 2>/dev/null || echo $(HOME)/go/bin/wails)
WEBKIT_41 := $(shell pkg-config --exists webkit2gtk-4.1 2>/dev/null && echo 1 || echo 0)
WAILS_TAGS := $(if $(filter 1,$(WEBKIT_41)),-tags webkit2_41,)

.PHONY: all test test-e2e build-daemon frontend-build build-desktop clean

all: test build-daemon

test:
	go test -v -race ./internal/... ./cmd/...

build-daemon:
	@mkdir -p build/bin
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(DAEMON_BIN) ./cmd/ffmpeg-gui-quorator

test-e2e: build-daemon
	python3 scripts/test_e2e_python_go.py

frontend-build:
	cd frontend && npm ci --no-audit --fund=false && npx tsc --noEmit && npm test && npm run build

build-desktop:
	@if [ ! -x "$(WAILS_BIN)" ]; then echo "Error: wails CLI not found ($(WAILS_BIN))"; exit 1; fi
	"$(WAILS_BIN)" build $(WAILS_TAGS) -ldflags "$(LDFLAGS)"

clean:
	rm -rf build/bin frontend/dist
