.PHONY: all test race bench cover fmt vet lint tidy docs

all: fmt vet test

test:
	go test -race ./...

bench:
	go test -bench=. -benchmem ./...

cover:
	go test -coverpkg=./... -coverprofile=coverage.out -covermode=atomic ./...
	go tool cover -func=coverage.out
	go tool cover -html=coverage.out -o coverage.html

fmt:
	go fmt ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

tidy:
	go mod tidy

docs:
	./docs/build.sh
