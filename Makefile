PLUGIN_DIR := com.kowalsky.opendeck-audio.sdPlugin
BIN_OUT := $(PLUGIN_DIR)/bin/opendeck-audio

.PHONY: all build test vet install install-symlink install-profile uninstall pack clean

all: build

build:
	@mkdir -p $(PLUGIN_DIR)/bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN_OUT) ./cmd/opendeck-audio

test:
	go test -race -v ./...

vet:
	go vet ./...

install: build
	bash scripts/install.sh

install-symlink: build
	bash scripts/install.sh --symlink

install-profile: build
	bash scripts/install-profile.sh

uninstall:
	bash scripts/uninstall.sh

pack: build
	bash scripts/pack.sh

clean:
	rm -rf $(PLUGIN_DIR)/bin dist coverage.out
