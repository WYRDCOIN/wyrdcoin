.PHONY: build run test test-blockchain-integration clean dev

BINARY := wyrdcoin-backend

build:
	go build -o $(BINARY) .

run:
	go run .

test:
	go test -v ./...

# Requires the bundled dev network's RPC endpoint; defaults to [::1]:45000.
test-blockchain-integration:
	NANO_RPC_URL="$${NANO_RPC_URL:-http://[::1]:45000}" go test -tags=integration -count=1 -v ./internal/blockchain -run '^TestLocalNode(HealthCheck|ReadOnlyClient)$$'

clean:
	rm -f $(BINARY)

dev:
	go run .
