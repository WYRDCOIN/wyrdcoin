.PHONY: build run test clean dev

BINARY := wyrdcoin-backend

build:
	go build -o $(BINARY) .

run:
	go run .

test:
	go test -v ./...

clean:
	rm -f $(BINARY)

dev:
	go run .
