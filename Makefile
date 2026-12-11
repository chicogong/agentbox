.PHONY: build test vet fmt clean

BINARY ?= agentbox

build:
	go build -o $(BINARY) ./cmd/agentbox

test:
	go test -race -v ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

clean:
	rm -f $(BINARY)
