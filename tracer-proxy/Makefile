BINARY   := tracer-proxy
CMD      := ./cmd

.PHONY: build run clean fmt vet

build:
	go build -o bin/$(BINARY) $(CMD)

run: build
	./bin/$(BINARY)

# Example: make run-custom UPSTREAM=http://localhost:7070 ADDR=:9091
run-custom: build
	./bin/$(BINARY) -addr $(ADDR) -upstream $(UPSTREAM)

clean:
	rm -rf bin/

fmt:
	go fmt ./...

vet:
	go vet ./...
