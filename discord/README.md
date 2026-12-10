# WYRDCOIN Discord Bot (Go)

Go bot for the WYRDCOIN community. It connects to the Discord gateway,
registers slash commands, and dispatches interactions.

Capabilities (see `docs/TASKS.md`):

1. `/balance` — query the invoking user's WYRD balance via the backend's
   public Discord-ID-keyed balance endpoint. The reply is ephemeral, so
   only the requesting user sees their own balance. Balances are public
   ledger data (see `docs/BALANCE_PRIVACY.md`), so no bot secret is
   required; abuse is bounded by the backend's per-IP `/api/` rate limit.
2. `/send <recipient> <amount>` — planned: start a send to another user
   (account address or Discord handle) by handing the user a web wallet
   confirmation link. Still a skeleton.

## Layout

```
discord/
├── main.go                     # entry point: config, commands, gateway
└── internal/
    ├── config/                 # environment configuration
    ├── bot/                    # gateway client, dispatcher, command registry
    │   ├── commands.go         # Command interface + Registry (extension point)
    │   ├── balance.go          # /balance implementation
    │   └── send.go             # /send skeleton
    └── wyrdcoin/               # backend Client interface, HTTP client, stub
```

## Extension points

- **New commands:** implement `bot.Command` (`Name`, `Description`,
  `Execute`) and register it in `main.go` via `bot.Registry`.
- **Backend access:** `wyrdcoin.HTTPClient` (used by `main.go`) implements
  `wyrdcoin.Client` against the public endpoints `GET /users/{discordId}/account`
  and `GET /users/{discordId}/balance`. `CreateSendIntent` still returns
  `ErrNotImplemented` until the send flow lands. `wyrdcoin.NewStubClient()`
  remains for tests. Endpoint paths are relative to `WYRDCOIN_API_URL`, so a
  URL behind NGINX must include the `/api` prefix (for example
  `https://host/api`); a direct backend URL does not.

## Configuration

Loaded from the environment (an optional `.env` file in the working
directory is read first; process environment wins):

| Variable                     | Required | Default                 | Purpose                       |
|------------------------------|----------|-------------------------|-------------------------------|
| `DISCORD_BOT_TOKEN`          | yes      | —                       | Discord bot token             |
| `WYRDCOIN_API_URL`           | no       | `http://127.0.0.1:8080` | WYRDCOIN backend base URL (include `/api` when behind NGINX) |
| `WYRDCOIN_BOT_SHARED_SECRET` | no       | —                       | Reserved for the upcoming trusted send flow; unused today (balances are public) |

Slash commands must be registered in the Discord Developer Portal (or via
the REST API) for them to appear; the skeleton does not automate that yet.

## Build and test

```bash
cd discord
go build ./...
go test ./...
```