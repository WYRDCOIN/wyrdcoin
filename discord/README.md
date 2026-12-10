# WYRDCOIN Discord Bot (Go skeleton)

Minimal, buildable skeleton for the WYRDCOIN Discord bot. It connects to
the Discord gateway, registers slash commands, and dispatches
interactions — but the wallet features are **not implemented yet**.

Planned capabilities (see `docs/TASKS.md`):

1. `/balance` — query the invoking user's WYRD balance.
2. `/send <recipient> <amount>` — start a send to another user (account
   address or Discord handle) by handing the user a web wallet
   confirmation link.

## Layout

```
discord/
├── main.go                     # entry point: config, commands, gateway
└── internal/
    ├── config/                 # environment configuration
    ├── bot/                    # gateway client, dispatcher, command registry
    │   ├── commands.go         # Command interface + Registry (extension point)
    │   ├── balance.go          # /balance skeleton
    │   └── send.go             # /send skeleton
    └── wyrdcoin/               # backend Client interface (stub implementation)
```

## Extension points

- **New commands:** implement `bot.Command` (`Name`, `Description`,
  `Execute`) and register it in `main.go` via `bot.Registry`.
- **Backend access:** implement `wyrdcoin.Client`
  (`ResolveAccount`, `GetBalance`, `CreateSendIntent`) with an authenticated
  HTTP client and swap out `wyrdcoin.NewStubClient()` in `main.go`.
  Balances are not exposed by the backend's public API for accounts the
  caller does not own (see `docs/BALANCE_PRIVACY.md`), so the production
  client must authenticate with the shared secret below.

## Configuration

Loaded from the environment (an optional `.env` file in the working
directory is read first; process environment wins):

| Variable                     | Required | Default                 | Purpose                       |
|------------------------------|----------|-------------------------|-------------------------------|
| `DISCORD_BOT_TOKEN`          | yes      | —                       | Discord bot token             |
| `WYRDCOIN_API_URL`           | no       | `http://127.0.0.1:8080` | WYRDCOIN backend base URL     |
| `WYRDCOIN_BOT_SHARED_SECRET` | no       | —                       | Shared secret for trusted backend queries |

Slash commands must be registered in the Discord Developer Portal (or via
the REST API) for them to appear; the skeleton does not automate that yet.

## Build and test

```bash
cd discord
go build ./...
go test ./...
```