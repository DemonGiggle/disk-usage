.PHONY: run build test

run:
	GO111MODULE=off go run .

build:
	GO111MODULE=off go build -o spaceboard .

test:
	GO111MODULE=off go test -race ./...
