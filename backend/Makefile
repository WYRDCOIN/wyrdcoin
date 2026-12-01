.PHONY: build run test test-blockchain-integration clean dev

BINARY := wyrdcoin-backend

build:
	go build -o $(BINARY) .

run:
	go run .

test:
	go test -v ./...

# Requires the local Nano node's RPC endpoint; defaults to [::1]:45000.
test-blockchain-integration:
	NANO_RPC_URL="$${NANO_RPC_URL:-http://[::1]:45000}" go test -tags=integration -v ./internal/blockchain -run TestLocalNodeHealthCheck

clean:
	rm -f $(BINARY)

dev:
	go run .
