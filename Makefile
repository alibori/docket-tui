BIN := bin/docket

.PHONY: build install test lint run demo

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/docket

install:
	CGO_ENABLED=0 go install -trimpath -ldflags "-s -w" ./cmd/docket

test:
	go test -race ./...

lint:
	golangci-lint run ./...

run: build
	./$(BIN)

demo: build
	./$(BIN) --demo
