# WYRDCOIN backend

The Go backend for the WYRDCOIN web wallet. It uses Discord to authenticate. You can view your balance and transaction history as well
as send payments.

## Build and run

### Start the dev node

The backend needs a running `nano_node` with RPC enabled. If you haven't checked out the node source, run `git submodule update --init --recursive node/nano-node` from the repository root. Follow the [Nano node build instructions](https://docs.nano.org/integration-guides/build-options/) using the bundled source in `node/nano-node`. The command below assumes the built binary is at `node/nano-node/nano_node`.

Rebuild the bundled node before using `wyrd_` addresses; an upstream or pre-fork binary is not compatible. From the repository root, start the node with a fresh dev data directory and leave it running:

```sh
cd node
./nano-node/nano_node --data_path ./nano_data/wyrd-dev --network dev --daemon --config rpc.enable=true
```

Use the [dev backend profile](.env.dev.example) with the local dev node; it points at `http://[::1]:45000` and uses a separate `wyrd-dev.db`. Do not reuse a database with pre-fork wallet enrollments. See the [network fork notes](../docs/NETWORK_FORK.md).

### Start the backend

Install Go 1.25.11 or newer, Make, and a C compiler. Run these commands from the repository root:

```sh
cd backend
cp -n .env.example .env
# Edit .env using the comments in .env.example.
CGO_ENABLED=1 make build
./wyrdcoin-backend
```

For development, `make run` builds and starts the server without writing a binary. Run it from `backend/` so it finds `.env`. The private API defaults to `http://127.0.0.1:8080`. Use the [NGINX frontend setup](../frontend/README.md) for browser access and per-client rate limiting.

You can make sure everything is working by sending a `GET` request to `/health`.

```sh
curl -i http://127.0.0.1:8080/health
# Through NGINX:
curl -i http://localhost:8000/api/health
```

It returns `200` when the db and the node RPC are reachable, or `503` with the status of each dependency.

## Configuration

The backend includes separate [dev](.env.dev.example) and [beta](.env.beta.example) profiles. They point to the corresponding local node RPC ports (`45000` for dev and `55000` for beta) and use separate databases. Keep the dev and beta data separate.

Copy the profile you want to run to a private local config file (`.env.*.local` is ignored by Git), add Discord credentials there if sign-in is needed, and set `APP_ENV_FILE` when starting the backend:

```sh
cp .env.dev.example .env.dev.local
APP_ENV_FILE=.env.dev.local make run

# For beta instead:
cp .env.beta.example .env.beta.local
APP_ENV_FILE=.env.beta.local make run
```

`APP_ENV_FILE` selects the dotenv file in place of the default `.env`; environment variables already set in the process take precedence. The generic [`.env.example`](.env.example) remains available for custom configurations.

## Tests and API reference

- `make test` runs the standard suite without a live node or Discord credentials. This includes integration tests for SQLite persistence and the authenticated wallet and transfer workflow over HTTP, using a simulated node, and for the authenticated WebSocket live-update endpoint (`/api/ws` in production). Run just those tests with `go test -run '^TestIntegration' ./...`.
- `make test-blockchain-integration` checks health and reads account info, history, and the genesis block from the bundled dev node. Start it with RPC enabled as shown above. The target defaults to `http://[::1]:45000`; set `NANO_RPC_URL` to override it. These tests never submit transfers.
- `make test-e2e-live` runs the HTTP wallet journey against a fresh dev node, with real signing, frontend-generated proof of work, submission, and ledger reads. It requires Node.js to run the frontend work generator. It starts the node itself with temporary data, loopback-only RPC, and peering disabled. Before any transfer it checks the RPC network name and dev genesis hash and refuses any mismatch. Build the bundled node first; use `make test-e2e-live E2E_NODE_BINARY=/path/to/nano_node` if your binary is elsewhere. The test uses only the published dev genesis key and does not use `NANO_RPC_URL`.
- The live-node E2E test stubs Discord. To smoke-test real sign-in, configure Discord using `.env.example`, start NGINX, visit `http://localhost:8000/api/auth/login` in a browser, authorize interactively if prompted, and verify that `/api/auth/me` returns your profile on the same origin.
- [`docs/api.md`](docs/api.md) documents the endpoint paths, response formats, pagination, and errors.
