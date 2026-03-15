BINARY  := echo-service
CMD     := ./cmd

.PHONY: build run clean fmt vet

build:
	go build -o bin/$(BINARY) $(CMD)

run: build
	./bin/$(BINARY)

run-addr: build
	./bin/$(BINARY) -addr $(ADDR)

clean:
	rm -rf bin/

fmt:
	go fmt ./...

vet:
	go vet ./...
