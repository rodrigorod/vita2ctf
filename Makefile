APP_NAME := vita2ctf
VERSION ?= v0.1.0
DIST_DIR := dist
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all test build build-windows build-linux build-darwin release clean

all: test build

test:
	go test -v -race ./...

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME) ./cmd/vita2ctf

build-windows:
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-windows-amd64.exe ./cmd/vita2ctf

build-linux:
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-linux-amd64 ./cmd/vita2ctf

build-darwin:
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-darwin-arm64 ./cmd/vita2ctf

release: build-windows build-linux build-darwin

clean:
	rm -rf $(DIST_DIR)
