BINARY  := k8s-mcp

.PHONY: build run clean fmt vet

build:
	go build -o bin/$(BINARY) .

run: build
	./bin/$(BINARY)

clean:
	rm -rf bin/

fmt:
	go fmt ./...

vet:
	go vet ./...
