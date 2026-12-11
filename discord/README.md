# WYRDCOIN Discord Bot (Go)

Go bot for the WYRDCOIN community. It connects to the Discord gateway,
registers slash commands, and dispatches interactions.

Capabilities (see `docs/TASKS.md`):

1. `/balance` — query the invoking user's total WYRD balance via the backend's
   public Discord-ID-keyed balance endpoint. The public reply mentions whose
   balance it is and shows only the total. Balances are public
   ledger data (see `docs/BALANCE_PRIVACY.md`), so no bot secret is
   required; abuse is bounded by the backend's per-IP `/api/` rate limit.
2. `/send <recipient> <amount>` — start a send to another user by handing
   the user a web wallet confirmation link. The recipient may be a `wyrd_...`
   account address or a Discord user mention. Mentions are resolved to
   account addresses through the backend's public
   `GET /users/{discordId}/account` lookup. Raw user IDs and human-readable
   Discord usernames are not accepted; the backend has no username directory,
   so the bot asks for a mention or an account address instead. The bot only
   builds the send link (`/?to=<account>&amount=<WYRD>&send_request_id=<id>`,
   the frontend's send-link contract) and replies ephemerally while it waits
   for the backend's short-lived SSE status. Only an accepted submission
   produces a public success follow-up; rejection, timeout, and status errors
   remain ephemeral. “Submitted” means accepted by the backend/node, not yet
   confirmed on the ledger. The user must still confirm the recipient and
   amount in the web wallet. The bot never sees private keys, prepares
   transfers, signs, or submits anything.

## Layout

```
discord/
├── main.go                     # entry point: config, commands, gateway
└── internal/
    ├── config/                 # environment configuration
    ├── bot/                    # gateway client, dispatcher, command registry
    │   ├── commands.go         # Command interface + Registry (extension point)
    │   ├── balance.go          # /balance implementation
    │   └── send.go             # /send implementation (confirmation links)
    └── wyrdcoin/               # backend Client interface, HTTP client, stub
```

## Extension points

- **New commands:** implement `bot.Command` (`Name`, `Description`,
  `Execute`) and register it in `main.go` via `bot.Registry`.
- **Backend access:** `wyrdcoin.HTTPClient` (used by `main.go`) implements
  `wyrdcoin.Client` against the public endpoints `GET /users/{discordId}/account`
  (recipient resolution for `/send`) and `GET /users/{discordId}/balance`
  (`/balance`). `wyrdcoin.NewStubClient()` remains for tests. Endpoint paths
  are relative to `WYRDCOIN_API_URL`, so a URL behind NGINX must include the
  `/api` prefix (for example `https://host/api`); a direct backend URL does
  not. The send flow needs no other backend access: transfer preparation
  and signing happen in the web wallet under the user's own session.

## Configuration

Loaded from the environment (an optional `.env` file in the working
directory is read first; process environment wins):

| Variable                     | Required | Default                 | Purpose                       |
|------------------------------|----------|-------------------------|-------------------------------|
| `DISCORD_BOT_TOKEN`          | yes      | —                       | Discord bot token             |
| `DISCORD_GUILD_ID`           | no       | —                       | Register commands in this guild for immediate development updates; unset registers globally |
| `WYRDCOIN_API_URL`           | no       | `http://127.0.0.1:8080` | WYRDCOIN backend base URL (include `/api` when behind NGINX) |
| `WYRDCOIN_BOT_SHARED_SECRET` | no       | —                       | Reserved for future trusted queries; unused today (all features use public endpoints) |
| `WYRDCOIN_WEB_WALLET_URL`    | no       | —                       | Web wallet dashboard base URL; `/send` confirmation links point here. Without it `/send` replies that the bot is not configured |

On startup, the bot fetches its application ID and idempotently bulk-registers
`/balance` and `/send` through Discord's application-command REST API. If
`DISCORD_GUILD_ID` is set, registration is guild-scoped and updates appear
quickly for development; otherwise commands are registered globally, which
may take time to propagate. The bot owns the application's slash-command set
and overwrites it during registration. The bot token must have permission to
manage application commands (include the `applications.commands` install
scope). No manual Developer Portal command creation is needed.

## Send flow security boundary

`/send` resolves the recipient to a public account address and validates a
positive WYRD amount (up to 30 decimal places). It generates an unpredictable
request ID and opens the backend SSE watcher before giving the user a private
link of the form `<web wallet>/?to=<account>&amount=<WYRD>&send_request_id=<id>`.
The wallet only pre-fills the send form; its review dialog or passphrase prompt
still gates signing. The bot waits up to the backend's three-minute status
window. Backend submit acceptance produces a public Discord follow-up; a
rejected, canceled, or timed-out send remains private (cancellation currently
appears as timeout because the wallet sends no explicit cancel event). A
public success means the backend/node accepted the block submission, not that
the block is ledger-confirmed. The bot holds no keys, never computes work,
and never submits transactions; the user's wallet confirmation is authoritative.

## Build and test

```bash
cd discord
go build ./...
go test ./...
```