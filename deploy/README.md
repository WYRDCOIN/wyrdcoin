# Private WYRDCOIN staging on the NAS

This deploys a **dev ledger with public fixture keys** in two long-running containers: one node and one wallet container with the frontend (NGINX) and backend (Go) supervised together. Use disposable wallets and no real funds. The same images can run the **beta** network locally instead; see [Local beta network](#local-beta-network). The staging wallet listener is loopback-only (wallet `18080`; backend `18081` and RPC `24500` also remain loopback-only). For the public beta domain, see the [public HTTPS proxy template](nginx-public.conf). The host reverse proxy is operator-managed; do not proxy or forward the backend or RPC ports. Staging peering and UPnP are disabled; beta peers use TCP `54000` with manual firewall/forwarding. See [the network launch checklist](../docs/NETWORK_FORK.md) for public launch prerequisites.

## Build and upload

Build on Linux x86-64, not on the NAS. Install Docker with Compose, Go 1.25.11 or newer, and a C compiler. From the parent checkout, fetch the pinned source with `git submodule update --init --recursive node/nano-node` and follow the [node build instructions](https://docs.nano.org/integration-guides/build-options/) for that source. Use a Linux amd64 binary compatible with the Debian Trixie image (no host-specific CPU flags); never use an upstream binary. The packaging script checks the submodule checkout, but cannot verify that a supplied executable was built from it.

Before using NAS tooling, create and fill in the ignored local connection file:

```sh
if [ ! -f deploy/.env.nas.local ]; then
  cp deploy/.env.nas.local.example deploy/.env.nas.local
  chmod 600 deploy/.env.nas.local
  # Edit the host, username, and SSH key path once in this ignored file.
fi
. deploy/.env.nas.local
```

Build and upload from the parent checkout:

```bash
node_binary=$(realpath node/nano-node/nano_node)  # adjust to your build output
make -C backend test-e2e-live E2E_NODE_BINARY="$node_binary"
bundle=$(go run ./scripts/cmd/build-staging "$node_binary")
go run ./scripts/cmd/upload-staging "$bundle"
```

The build uses committed backend source, deployment files, and public assets from the parent checkout. It packages three images (node, combined wallet/frontend/backend, and the Discord bot). The bundle contains staging and beta Compose manifests, release tags, build metadata, images, and checksums; it does not include credentials or data. The upload verifies checksums on both ends, refuses to overwrite an existing release directory, and prints the new path. It does not run Docker or switch releases. Treat each archive as an immutable release unit: its image tags are tied to the recorded parent and node commits. Load only images from the selected release archive; do not rebuild or pull mutable tags when deploying.

If key access is not set up, source `deploy/.env.nas.local` and run `go run ./scripts/cmd/setup-nas-ssh` from a terminal. The host, username, and key path are read from `WYRDCOIN_NAS_HOST`, `WYRDCOIN_NAS_USER`, and `WYRDCOIN_SSH_KEY`; keep those values only in the ignored local env file. Use a trusted NAS host key, and load a passphrase-protected key into your agent first. Docker stays admin-only; don't loosen `docker.sock` permissions.

## Install or upgrade

**Keep the Compose project name `wyrdcoin-staging` across releases.** Its named volumes `wyrdcoin-staging_ledger` and `wyrdcoin-staging_wallet` hold the ledger and SQLite database. The release directory can change without changing those volumes. Never use `down -v` or remove/prune these volumes during a release. Fresh volumes inherit the data-directory ownership from the corresponding image, so Compose only starts the node and wallet containers. These manifests use Linux host networking for loopback binds; Docker's user namespace remapping must not apply to these containers.

Before upgrading, keep the previous release directory (including its image archive) and check compatibility with its data formats. If a release changes the ledger or SQLite schema, stop the stack and back up both volumes together before upgrading. Restore that matching backup before rolling back an incompatible change; swapping containers does not undo data migrations.

On the NAS, `~/wyrdcoin-staging-8da0eeb/.env` already contains staging OAuth credentials. Leave that file private (`600`) and reuse it across releases; the new `release.env` overrides only the tag. For a new public beta installation, point `settings` below at a private env file of your own with `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `DISCORD_REDIRECT_URI=https://wyrdcoin.beta.pixellight.me/api/auth/callback`, and `DISCORD_BOT_TOKEN` (the token from the Discord Developer Portal). Optionally set `DISCORD_GUILD_ID` to register slash commands in a test guild immediately; omit it to register globally. Keep the bot token in this private runtime env only; Compose configures the bot to use the HTTPS API at `https://wyrdcoin.beta.pixellight.me/api` and web wallet at `https://wyrdcoin.beta.pixellight.me`. Keep it mode `600`; it is passed only at runtime and is never a Docker build argument or embedded in the image. The bot talks to the backend over loopback and needs no additional shared secret. Register that exact callback in the Discord Developer Portal. Never put credentials in the bundle or source tree.

Before public activation, point both `wyrdcoin.beta.pixellight.me` and `wyrdcoin.bot.pixellight.me` DNS records at this host, provision a TLS certificate covering both names, and have the operator install/enable `nginx-public.conf` after substituting the actual certificate paths. It redirects HTTP to HTTPS and routes both hosts only to loopback wallet port 18080; the bot itself is a Discord gateway client and does not serve HTTP. Ensure firewall policy permits public 80/443 only. DNS, certificate issuance, firewall changes, and host-level NGINX activation are outside this repository.

```sh
settings="$HOME/wyrdcoin-staging-8da0eeb/.env"
cd "$HOME/wyrdcoin-staging-<tag>"  # use the path printed by the upload
sha256sum -c SHA256SUMS &&
  sudo /usr/local/bin/docker load -i images.tar.gz &&
  sudo /usr/local/bin/docker compose -p wyrdcoin-staging \
    --env-file "$settings" --env-file release.env up -d --pull never
curl -fsS http://127.0.0.1:18080/api/health
```

### Deploying beta on the NAS

Beta uses a separate Compose project and separate `beta_ledger`/`beta_wallet` volumes, but reuses the staging listener ports. Stop the old staging containers before starting beta; do not remove the staging volumes. From the uploaded release directory, verify and load its images, then use the beta manifest:

```sh
sha256sum -c SHA256SUMS
sudo /usr/local/bin/docker load -i images.tar.gz
settings="$HOME/wyrdcoin-staging-8da0eeb/.env" # private runtime settings; do not print or commit
sudo /usr/local/bin/docker stop wyrdcoin-staging-backend-1 wyrdcoin-staging-web-1 wyrdcoin-staging-node-1
sudo /usr/local/bin/docker compose -p wyrdcoin-beta -f compose.beta.yaml \
  --env-file "$settings" --env-file release.env up -d --pull never
```

Check `/api/health` on loopback and the node `version` RPC before enabling public access. The beta node listens for peers on TCP 54000. Allow/forward only TCP 54000 at the router and NAS firewall; keep wallet 18080, backend 18081, and RPC 55000 private. Set `NANO_DEFAULT_PEER` in the private settings file only when connecting to a known beta peer. With no peer seed, the first node accepts inbound peers but cannot initiate connections to unknown nodes. Do not use `down -v`; beta data is separate and its genesis voting key must be loaded into a fresh beta ledger once.

## Updating one component

A release archive is the source of truth: verify its `SHA256SUMS`, load `images.tar.gz`, and use the accompanying `compose.yaml` and `release.env`. Keep the three service tags in `release.env` coherent unless intentionally testing a mixed release. To select one component from another loaded release, make a private env file containing exactly that component's override (do not edit the archived files). For example, from the selected base release directory:

```sh
printf '%s\n' 'WYRDCOIN_NODE_RELEASE=<exact-tag-from-the-other-release>' > component.env
chmod 600 component.env
sudo docker compose -p wyrdcoin-staging --env-file "$settings" \
  --env-file release.env --env-file component.env \
  up -d --no-deps node
```

For wallet or Discord, use exactly one variable respectively: `WYRDCOIN_WALLET_RELEASE` with service `wallet`, or `WYRDCOIN_DISCORD_RELEASE` with service `discord`. The tag must identify an image already loaded from a verified release archive. `--no-deps` prevents Compose from restarting peers; it does not establish compatibility. Wallet/frontend/backend is a single combined image and cannot be split or independently upgraded. Mixed-version compatibility is not guaranteed. Use a full coherent release for API, RPC, network protocol, ledger, or schema changes; preserve backups and deployment records. A component Compose override can alternatively set only `services.<service>.image` to the exact tag, but the private component env shown here uses the manifest's per-service tag variables.
Retry readiness after a few seconds if needed. Expect `{"status":"ok","database":"ok","node":"ok"}`. If it stays unhealthy, run `logs --tail=100` in place of `up -d --pull never`. The wallet's auth routes return `503` if OAuth hasn't been configured. The bot starts alongside the wallet and uses the configured Discord token; `WYRDCOIN_API_URL` is set internally to the local backend.

From your workstation, keep this tunnel open and visit `http://localhost:18080` (use `localhost` to match the OAuth callback):

```sh
. deploy/.env.nas.local
ssh -i "$WYRDCOIN_SSH_KEY" -o IdentitiesOnly=yes -o ExitOnForwardFailure=yes \
  -N -L 127.0.0.1:18080:127.0.0.1:18080 "$WYRDCOIN_NAS_USER@$WYRDCOIN_NAS_HOST"
```

On the NAS, SSH forwarding can stay disabled globally; restrict local forwarding to the required loopback destinations. Include `127.0.0.1:18080` for the wallet and `127.0.0.1:55000` for beta RPC (and `127.0.0.1:24500` only if dev staging RPC is needed). After an upgrade, check Discord sign-in and send/receive between disposable wallets.

## Bootstrap funds

Use `scripts/cmd/staging-send` to fund a disposable wallet from either the dev staging genesis account or the beta genesis account. It connects only to loopback RPC (use an SSH tunnel remotely), verifies the network name and exact genesis hash, validates that the supplied key controls that network's genesis account, and asks you to confirm the recipient and amount before signing.

The dev genesis key is a public fixture, but still handle it as a credential. The beta key is private and lives in `genesis_beta_keypair.json` (mode `600`, never commit it). The tool never accepts a key on the command line or prints it; it refuses key files readable by other users and any non-loopback RPC endpoint. The numbered steps below are for dev staging; the beta-specific tunnel and command follow them.

1. Open a tunnel to the staging RPC. The NAS account needs local forwarding permission for port 24500 (`PermitOpen 127.0.0.1:24500`):

   ```sh
   . deploy/.env.nas.local
   ssh -i "$WYRDCOIN_SSH_KEY" -o IdentitiesOnly=yes -o ExitOnForwardFailure=yes \
     -N -L 127.0.0.1:24500:127.0.0.1:24500 "$WYRDCOIN_NAS_USER@$WYRDCOIN_NAS_HOST"
   ```

2. Provide the genesis key, for example in a protected file (the fixture key lives in `genesis_dev_keypair.json`):

   ```sh
   install -m 600 /dev/null ~/.wyrdcoin/staging-genesis.key
   # write the private key into it, then:
   chmod 600 ~/.wyrdcoin/staging-genesis.key
   ```

   or `export WYRD_GENESIS_PRIVATE_KEY=<key>` instead of `--key-file`.

3. Send (amount in WYRD, up to 30 decimal places; 1 WYRD = 10^30 raw units):

   ```sh
   go run ./scripts/cmd/staging-send \
     --key-file ~/.wyrdcoin/staging-genesis.key \
     "$RECIPIENT_ACCOUNT" 1.5
   ```

   The command shows the RPC endpoint, network identity, genesis balance, recipient, and amount, then requires you to type `send` before anything is submitted (skip with `--yes` only in trusted automation). On success it prints the accepted block hash.

For beta, the same command selects the beta genesis and defaults to RPC port 55000. For the NAS, create a local tunnel and run it from the repository root:

```sh
. deploy/.env.nas.local
ssh -i "$WYRDCOIN_SSH_KEY" -o IdentitiesOnly=yes \
  -N -L 127.0.0.1:15500:127.0.0.1:55000 "$WYRDCOIN_NAS_USER@$WYRDCOIN_NAS_HOST"
# In another terminal (source the local env file there too):
go run ./scripts/cmd/staging-send --network beta \
  --rpc-url http://127.0.0.1:15500 "$RECIPIENT_ACCOUNT" 1
```

The beta command reads the mode-`600` `genesis_beta_keypair.json` from the repository root by default. Type `send` at the confirmation prompt only after verifying the beta network ID, genesis account, recipient, and amount. `--key-file` (raw hex only) or `WYRD_GENESIS_PRIVATE_KEY` can override the default key source. The SSH account must be permitted to forward to `127.0.0.1:55000`; do not publish that RPC port.

Limitations: one send per invocation, no batching or max-amount convenience, and the balance check reflects the node's state at confirmation time. The endpoint and confirmation prompt are safeguards; always verify the network ID, RPC endpoint, recipient, and amount.

## Local beta network

The node and wallet images run a **beta** network locally (the staging bundle also includes a Discord bot image): the network is selected at
runtime, so `deploy/compose.beta.yaml` reuses the `wyrdcoin/staging-node` and
`wyrdcoin/staging-wallet` images and only changes the node command line
(`--network beta`, voting enabled) and the RPC port (beta default 55000).
Beta is a disposable test network with a fixed 100,000,000 WYRD supply in its
genesis account; use it for end-to-end checks, never real funds. The wallet
keeps the staging listeners (wallet 18080, backend 18081, RPC 55000, all
loopback-only), so stop any local staging stack before starting this one; the
two cannot share ports. Beta P2P listens on TCP 54000. To accept inbound
peers, allow/forward TCP 54000 to the host in both the edge router and host
firewall. Do not expose RPC 55000, backend 18081, or wallet listener 18080.
The node enables normal peer reachout and bootstrap; set `NANO_DEFAULT_PEER`
to a known beta peer address (optionally with `:54000`) when one is available.
With no seed peer configured, it can accept incoming peers but cannot initiate
connections to unknown nodes. UPnP remains disabled.

Build the node and wallet images on the host with either Docker or rootless Podman (verified
with rootless Podman 6.x and podman-compose). From a checkout with the node
built (`node/nano-node/nano_node`), assemble the build context and build both
targets. The Discord bot image is produced by the staging bundle builder along with the other images; its image tag is `wyrdcoin/staging-discord:<release>`.

```sh
ctx=/tmp/wyrdcoin-ctx
mkdir -p "$ctx/bin" "$ctx/frontend"
install -m 0755 node/nano-node/nano_node "$ctx/bin/"
(cd backend && go build -trimpath -o "$ctx/bin/wyrdcoin-backend" .)
(cd scripts && go build -trimpath -o "$ctx/bin/wallet-entrypoint" ./cmd/wallet-entrypoint)
cp -r frontend/public "$ctx/frontend/public"
cp deploy/supervisord.conf "$ctx/"
sed -e 's|build/nginx/|/tmp/wyrdcoin-nginx-|g' \
    -e 's|127.0.0.1:8000|127.0.0.1:18080|' \
    -e 's|127.0.0.1:8080|127.0.0.1:18081|' \
    deploy/nginx.conf > "$ctx/nginx-staging.conf"
podman build --target node -t wyrdcoin/staging-node:beta-local -f deploy/staging.Dockerfile "$ctx"
podman build --target wallet -t wyrdcoin/staging-wallet:beta-local -f deploy/staging.Dockerfile "$ctx"
```

Start the stack and check it:

```sh
cd deploy
WYRDCOIN_RELEASE=beta-local podman-compose -p wyrdcoin-beta -f compose.beta.yaml up -d
curl -fsS http://127.0.0.1:18080/api/health   # {"status":"ok","database":"ok","node":"ok"}
curl -s -d '{"action":"version"}' http://127.0.0.1:55000
```

The `version` response must report `"network": "beta"` and the beta genesis
hash `5812D4BE635A93787B5EFCF02076B7F838A2FE52E803208AE212A1D0CE3545FF`.

Load the beta genesis key once per ledger volume so the node votes and
confirms its own blocks (the key lives in `genesis_beta_keypair.json`, mode
600, never committed):

```sh
go run ./scripts/cmd/generate-genesis load-key --network beta \
  --rpc-url http://127.0.0.1:55000
```

The `dev-send` tool is restricted to the development network. For beta sends,
use `staging-send --network beta`, which verifies the beta genesis identity and
uses the protected beta keypair file to sign the send block locally and
submit it over the private node RPC. Keep the genesis key loaded in the node
wallet so the beta node can vote and confirm blocks. Verify a send with
`block_info` (`"confirmed": "true"`); funds sent to an account that
has not sent a block yet appear as a confirmed `receivable` in
`account_balance`, which is how the backend wallet reads them.

Ledger and wallet data live in the `wyrdcoin-beta` project's `beta_ledger` and
`beta_wallet` volumes and survive `podman-compose restart`. Stop with
`down` (never `down -v` unless you intend to discard the ledger):

```sh
WYRDCOIN_RELEASE=beta-local podman-compose -p wyrdcoin-beta -f compose.beta.yaml down
```

## Roll back

For a data-compatible rollback, rerun the install commands from the **previous** release directory with the same OAuth settings and project name. Compose will replace the containers without deleting either volume. For the original `~/wyrdcoin-staging-8da0eeb` release, use its original Compose command (it predates `release.env`):

```sh
cd ~/wyrdcoin-staging-8da0eeb
sudo /usr/local/bin/docker load -i images.tar.gz &&
  sudo /usr/local/bin/docker compose -p wyrdcoin-staging up -d --pull never
curl -fsS http://127.0.0.1:18080/api/health
```
