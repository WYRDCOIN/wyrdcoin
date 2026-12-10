# Are balances public knowledge given an address?

**Short answer: yes at the ledger level, no through the current public service surface.**

WYRDCOIN has no on-ledger privacy mechanism. If you can read the ledger, you can
compute the balance of any address. What is *not* currently possible is reading the
ledger over the public internet, because every deployment keeps the node's RPC
loopback-only and the backend API never answers balance questions about accounts it
does not own.

## 1. Ledger level: balances are public by design

The fork inherits Nano's ledger model, where privacy is not a feature:

- An account address **is** the account's public key (`wyrd_...`, derived from the
  signing key). Address → balance is a public lookup, not a secret.
- Every block records send amounts and destination addresses in the clear, and the
  account's public key appears in its open block. Balances and full transaction
  histories are derivable by anyone who has the chain data.
- Any full node, or any node peered with the network, can answer `account_balance`
  and `account_history` for **any** address. The backend itself relies on exactly
  this property: it queries the node RPC (`account_balance`, `account_history`,
  `account_info`) for accounts it is operating on, including during transfers.
- Nothing in the fork encrypts or commits to hidden amounts; the fixed-supply beta
  change (`docs/NETWORK_FORK.md`) does not alter visibility of balances.

So the accurate statement is: **given an address, the balance is public knowledge to
anyone with access to a node on the network.** There is no way to make a single
address's balance private within this ledger.

## 2. Current deployments: no public RPC, one public balance lookup

An outside party on the internet cannot obtain a balance over any WYRDCOIN
service except the single Discord-ID-keyed backend lookup added for the Discord
bot:

- **Node RPC is loopback-only.** The node's RPC bind address defaults to the IPv6
  loopback (`node_rpc_config` / `nano/lib/rpcconfig.cpp`), and no deployment
  overrides it to a routable address: the local dev launcher (`scripts/cmd/dev`)
  leaves it at the default, and the staging/beta stacks bind explicitly
  (`--rpcconfig 'address="::ffff:127.0.0.1"'`, `deploy/compose.staging.yaml`,
  `deploy/compose.beta.yaml`). The RPC also runs with `enable_control=true`, so it
  must never be exposed publicly.
- **NGINX only proxies the backend** (`deploy/nginx.conf`); it does not expose the
  node.
- **The backend API's only public balance lookup is keyed by Discord ID.** All
  wallet routes (`GET /api/wallet`, history, incoming, transfer prepare/submit,
  claims, `/ws`) require the session cookie and are scoped to the signed-in user's
  own accounts (`backend/internal/api/routes.go`). The unauthenticated data
  endpoints are `GET /api/users/{discordId}/account`, which maps a Discord user ID
  to the public account address, and `GET /api/users/{discordId}/balance`, which
  additionally returns that account's confirmed raw-unit amounts for the Discord
  bot (see `backend/docs/api.md`). There is still no endpoint that answers balance
  questions about an arbitrary account address.

## 3. Caveats

- **Public ≠ anonymous.** Addresses are public identifiers, and the
  `GET /api/users/{discordId}/account` endpoint publicly maps Discord IDs to
  addresses. Anyone who runs a node (or peering exists on the network) can track
  every address's balance and transaction history over time, and can correlate
  addresses with Discord users.
- **Opening the network changes the answer.** The beta launch plan includes
  multi-node peering (`docs/NETWORK_FORK.md`). Once nodes peer beyond a trusted
  set — or if anyone exposes node RPC or a balance endpoint — balances become
  globally queryable. Treat every deployed balance as public the moment the
  network is not strictly loopback/private.
- **Implication for the Discord bot** (implemented): balances are public ledger
  data, so a shared-secret bot authentication is *not* required for privacy
  reasons and that step was skipped per the task list's own rule. The bot's
  balance feature uses the public `GET /api/users/{discordId}/balance` route;
  abuse is handled by the existing per-IP `/api/` rate limit in NGINX and the
  fact that the route only answers for registered Discord IDs, not arbitrary
  addresses. A bot-authenticated route can be introduced later if abuse control
  tightens, but no privacy requirement forces it.

## Where this is enforced in code

| Layer | Fact | Source |
| --- | --- | --- |
| Ledger | Balances/history derivable for any address; no privacy features | `node/nano-node` (Nano fork); backend RPC usage in `backend/internal/blockchain/accounts.go` |
| Node RPC bind | Loopback-only by default; explicit in staging/beta | `node/nano-node/nano/lib/rpcconfig.cpp`, `deploy/compose.staging.yaml`, `deploy/compose.beta.yaml`, `scripts/cmd/dev` |
| Backend API | Session-only, own-account-only wallet routes; no arbitrary balance lookup | `backend/internal/api/routes.go`, `backend/handlers/wallet_handler.go` |
| Public lookup | Discord ID → address and confirmed balance | `backend/handlers/user_handler.go`, `backend/docs/api.md` |