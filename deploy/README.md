# Private WYRDCOIN staging on the NAS

This deploys a **dev ledger with public fixture keys** in two long-running containers: one node and one wallet container with the frontend (NGINX) and backend (Go) supervised together. Use disposable wallets and no real funds. The wallet is reachable via an SSH tunnel, not a public listener. The three host listeners are loopback-only (wallet `18080`, backend `18081`, RPC `24500`); node peering and UPnP are disabled. Do not proxy or forward the RPC port. See [the network launch checklist](../docs/NETWORK_FORK.md) for public launch prerequisites.

## Build and upload

Build on Linux x86-64, not on the NAS. Install Docker with Compose, Go 1.25.11 or newer, and a C compiler. From the parent checkout, fetch the pinned source with `git submodule update --init --recursive node/nano-node` and follow the [node build instructions](https://docs.nano.org/integration-guides/build-options/) for that source. Use a Linux amd64 binary compatible with the Debian Trixie image (no host-specific CPU flags); never use an upstream binary. The packaging script checks the submodule checkout, but cannot verify that a supplied executable was built from it.

```bash
node_binary=$(realpath node/nano-node/nano_node)  # adjust to your build output
make -C backend test-e2e-live E2E_NODE_BINARY="$node_binary"
bundle=$(go run ./scripts/cmd/build-staging "$node_binary")
go run ./scripts/cmd/upload-staging "$bundle"
```

The build uses committed backend source, deployment files, and public assets from the parent checkout. It packages two images (node and combined wallet/frontend/backend). The bundle contains the Compose file, release tag, build metadata, images, and checksums; it does not include credentials or data. The upload verifies checksums on both ends, refuses to overwrite an existing release directory, and prints the new path. It does not run Docker or switch releases.

If key access is not set up, run `go run ./scripts/cmd/setup-nas-ssh` from a terminal. The upload uses `${WYRDCOIN_SSH_KEY}` unless `WYRDCOIN_SSH_KEY` is set. Use a trusted NAS host key, and load a passphrase-protected key into your agent first. Docker stays admin-only; don't loosen `docker.sock` permissions.

## Install or upgrade

**Keep the Compose project name `wyrdcoin-staging` across releases.** Its named volumes `wyrdcoin-staging_ledger` and `wyrdcoin-staging_wallet` hold the ledger and SQLite database. The release directory can change without changing those volumes. Never use `down -v` or remove/prune these volumes during a release. Fresh volumes inherit the data-directory ownership from the corresponding image, so Compose only starts the node and wallet containers. These manifests use Linux host networking for loopback binds; Docker's user namespace remapping must not apply to these containers.

Before upgrading, keep the previous release directory (including its image archive) and check compatibility with its data formats. If a release changes the ledger or SQLite schema, stop the stack and back up both volumes together before upgrading. Restore that matching backup before rolling back an incompatible change; swapping containers does not undo data migrations.

On the NAS, `~/wyrdcoin-staging-8da0eeb/.env` already contains staging OAuth credentials. Leave that file private (`600`) and reuse it across releases; the new `release.env` overrides only the tag. For a new installation, point `settings` below at a private env file of your own with `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, and `DISCORD_REDIRECT_URI=http://localhost:18080/api/auth/callback`. Register that exact callback in the Discord Developer Portal. Never put credentials in the bundle or source tree.

```sh
settings="$HOME/wyrdcoin-staging-8da0eeb/.env"
cd "$HOME/wyrdcoin-staging-<tag>"  # use the path printed by the upload
sha256sum -c SHA256SUMS &&
  sudo /usr/local/bin/docker load -i images.tar.gz &&
  sudo /usr/local/bin/docker compose -p wyrdcoin-staging \
    --env-file "$settings" --env-file release.env up -d --pull never
curl -fsS http://127.0.0.1:18080/api/health
```

Retry readiness after a few seconds if needed. Expect `{"status":"ok","database":"ok","node":"ok"}`. If it stays unhealthy, run `logs --tail=100` in place of `up -d --pull never`. The wallet's auth routes return `503` if OAuth hasn't been configured.

From your workstation, keep this tunnel open and visit `http://localhost:18080` (use `localhost` to match the OAuth callback):

```sh
ssh -i ${WYRDCOIN_SSH_KEY} -o IdentitiesOnly=yes -o ExitOnForwardFailure=yes \
  -N -L 127.0.0.1:18080:127.0.0.1:18080 ${WYRDCOIN_NAS_USER}@${WYRDCOIN_NAS_HOST}
```

On the NAS, SSH forwarding can stay disabled globally; the staging account needs local forwarding with `PermitOpen 127.0.0.1:18080`. After an upgrade, check Discord sign-in and send/receive between disposable staging wallets.

## Roll back

For a data-compatible rollback, rerun the install commands from the **previous** release directory with the same OAuth settings and project name. Compose will replace the containers without deleting either volume. For the original `~/wyrdcoin-staging-8da0eeb` release, use its original Compose command (it predates `release.env`):

```sh
cd ~/wyrdcoin-staging-8da0eeb
sudo /usr/local/bin/docker load -i images.tar.gz &&
  sudo /usr/local/bin/docker compose -p wyrdcoin-staging up -d --pull never
curl -fsS http://127.0.0.1:18080/api/health
```
