.PHONY: build test demo lint clean

VERSION ?= dev

build:
	go build -ldflags "-s -w -X main.version=$(VERSION)" -o bin/agentattic ./cmd/agentattic

test:
	go vet ./...
	go test -race -count=1 ./...
	node --check internal/server/ui/app.js

lint:
	test -z "$$(gofmt -l .)"

demo: build
	rm -rf /tmp/agentattic-demo
	./bin/agentattic demo /tmp/agentattic-demo
	./bin/agentattic --home /tmp/agentattic-demo/home --data /tmp/agentattic-demo/vault serve --open

clean:
	rm -rf bin dist
