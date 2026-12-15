VERSION ?= 1.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)
GO ?= go

.PHONY: all build server client test vet clean

all: build

build: server client

server:
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/p2page-server ./cmd/p2page-server

client:
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/p2page-client ./cmd/p2page-client

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

clean:
	rm -rf bin
