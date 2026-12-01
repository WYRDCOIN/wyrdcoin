# WYRDCOIN backend

The Go backend for the WYRDCOIN web wallet. It uses Discord to authenticate. You can view your balance and transaction history as well
as send payments.

## Build and run

### Start the dev node

The backend needs a running `nano_node` with RPC enabled. If you haven't checked out the node source, run `git submodule update --init --recursive node/nano-node` from the repository root. Follow the [Nano node build instructions](https://docs.nano.org/integration-guides/build-options/) using the bundled source in `node/nano-node`. The command below assumes the built binary is at `node/nano-node/nano_node`.

From the repository root, start the node in a separate terminal and leave it running:

```sh
cd node
./nano-node/nano_node --data_path ./nano_data/dev --network dev --daemon --config rpc.enable=true
```

Set `NANO_RPC_URL` for the dev node in `backend/.env`; see the comments in [`.env.example`](.env.example).

### Start the backend

Install Go 1.25.11 or newer, Make, and a C compiler. Run these commands from the repository root:

```sh
cd backend
cp -n .env.example .env
# Edit .env using the comments in .env.example.
CGO_ENABLED=1 make build
./wyrdcoin-backend
```

For development, `make run` builds and starts the server without writing a binary. Run it from `backend/` so it finds `.env`. The server defaults to `http://localhost:8080`.

You can make sure everything is working by sending a `GET` request to `/health`.

```sh
curl -i http://localhost:8080/health
```

It returns `200` when the db and the node RPC are reachable, or `503` with the status of each dependency.

## Configuration

See the comments in [`.env.example`](.env.example) for settings and deployment guidance.

## Tests and API reference

- `make test` runs the standard suite without a live node or Discord credentials. This includes integration tests for SQLite persistence and the authenticated wallet and transfer workflow over HTTP, using a simulated node. Run just those tests with `go test -run '^TestIntegration' ./...`.
- `make test-blockchain-integration` checks health and reads account info, history, and the genesis block from the bundled dev node. Start it with RPC enabled as shown above. The target defaults to `http://[::1]:45000`; set `NANO_RPC_URL` to override it. These tests never submit transfers.
- [`docs/api.md`](docs/api.md) documents the endpoint paths, response formats, pagination, and errors.
