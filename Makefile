BIN     := torget
PKG     := ./cmd/torget
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w

.PHONY: build run test check fmt docker clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) $(PKG)

run: build
	./$(BIN) -config torget.toml

test:
	go test -race ./...

check:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "gofmt needed" && exit 1)
	go build ./... && go vet ./... && go test -race ./...

fmt:
	gofmt -w .

docker:
	docker build -t torget:$(VERSION) .

clean:
	rm -f $(BIN)
