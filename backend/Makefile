.PHONY: build run test test-blockchain-integration test-e2e-live clean dev

BINARY := wyrdcoin-backend
E2E_NODE_BINARY ?= ../node/nano-node/nano_node

build:
	go build -o $(BINARY) .

run:
	go run .

test:
	go test -v ./...

# Requires the bundled dev network's RPC endpoint; defaults to [::1]:45000.
test-blockchain-integration:
	NANO_RPC_URL="$${NANO_RPC_URL:-http://[::1]:45000}" go test -tags=integration -count=1 -v ./internal/blockchain -run '^TestLocalNode(HealthCheck|ReadOnlyClient)$$'

test-e2e-live:
	@command -v node >/dev/null || { echo 'Install Node.js to run the frontend work generator.' >&2; exit 1; }
	@test -x "$(abspath $(E2E_NODE_BINARY))" || { echo 'Build the dev node or set E2E_NODE_BINARY to its executable.' >&2; exit 1; }
	WYRDCOIN_E2E_NODE_BINARY="$(abspath $(E2E_NODE_BINARY))" go test -tags=e2e -count=1 -v ./tests/e2e -run '^(TestLiveDevNodeWalletJourney|TestDevNetworkGuard)$$'

clean:
	rm -f $(BINARY)

dev:
	go run .
