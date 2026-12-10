# WYRDCOIN Discord Bot (Go)

Go bot for the WYRDCOIN community. It connects to the Discord gateway,
registers slash commands, and dispatches interactions.

Capabilities (see `docs/TASKS.md`):

1. `/balance` — query the invoking user's WYRD balance via the backend's
   public Discord-ID-keyed balance endpoint. The reply is ephemeral, so
   only the requesting user sees their own balance. Balances are public
   ledger data (see `docs/BALANCE_PRIVACY.md`), so no bot secret is
   required; abuse is bounded by the backend's per-IP `/api/` rate limit.
2. `/send <recipient> <amount>` — start a send to another user by handing
   the user a web wallet confirmation link. The recipient may be a `wyrd_...`
   account address or a Discord user (mention `@name` or user ID); mentions
   and IDs are resolved to account addresses through the backend's public
   `GET /users/{discordId}/account` lookup. Human-readable Discord
   usernames are not supported: the backend has no username directory, so
   the bot asks for a mention or an account address instead. The bot only
   builds the send link (`/?to=<account>&amount=<WYRD>`, the frontend's
   send-link contract) and replies ephemerally; the user must still confirm
   the recipient and amount in the web wallet, which is the authoritative
   confirmation. The bot never sees private keys, prepares server-side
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
| `WYRDCOIN_API_URL`           | no       | `http://127.0.0.1:8080` | WYRDCOIN backend base URL (include `/api` when behind NGINX) |
| `WYRDCOIN_BOT_SHARED_SECRET` | no       | —                       | Reserved for future trusted queries; unused today (all features use public endpoints) |
| `WYRDCOIN_WEB_WALLET_URL`    | no       | —                       | Web wallet dashboard base URL; `/send` confirmation links point here. Without it `/send` replies that the bot is not configured |

Slash commands must be registered in the Discord Developer Portal (or via
the REST API) for them to appear; the bot does not automate registration
yet. Register `/send` with two required STRING options named `recipient`
and `amount`.

## Send flow security boundary

`/send` resolves the recipient to a public account address, validates the
amount as a positive WYRD value (up to 30 decimal places, matching the web
wallet's send-link parser), and replies ephemerally with a link of the form
`<web wallet>/?to=<account>&amount=<WYRD>`. Nothing is sent until the user
opens the link and confirms in the web wallet: the send link only pre-fills
the send form, and the wallet's review dialog or passphrase prompt still
gates signing. The bot holds no keys, never computes work, and never
submits transactions; the user's wallet confirmation is authoritative.

## Build and test

```bash
cd discord
go build ./...
go test ./...
```