# WYRDCOIN - Weird Girl City Coin

A fun, community-driven crypto coin project for a community of weird girls! WYRDCOIN uses a fork of the Nano node, not the Nano network. See the [network fork status and launch checklist](docs/NETWORK_FORK.md) and the [balance privacy notes](docs/BALANCE_PRIVACY.md) (balances are public ledger data; the only public balance surface is the Discord-ID-keyed backend lookup used by the Discord bot).

## Overview

WYRDCOIN is a lightweight, low-cost crypto wallet and community platform that combines:
- A Nano-based blockchain for instant, fee-free transactions
- A web-based wallet for sending, receiving, and holding WYRDCOIN
- Discord integration for easy authentication and balance checking

## High-Level Plan

### Phase 1: Core Blockchain Setup (Backend)
- Fork Nano and configure for WYRDCOIN token

### Phase 2: Web Wallet Backend
- Set up wallet database (SQLite)
- Implement basic wallet API endpoints:
  - `GET /wallet/balance` - Check user balance
  - `POST /wallet/transfer` - Send WYRD to another address
  - `POST /wallet/register` - Register new user wallet
- Discord auth

### Phase 3: Web Wallet Frontend
- Build responsive web interface with:
  - Dashboard showing balance and recent transactions
  - Send forms
  - Transaction history
- Tech stack: basic html/css/javascript

### Phase 4: Discord Integration
- Discord OAuth2 authentication
- Commands:
  - `!balance` - Check your WYRD balance
  - `!send <address> <amount>` - Transfer WYRD
  - `!claim` - Register wallet and claim initial tokens

## Technical Stack

| Component | Technology |
|-----------|------------|
| Blockchain | Nano (forked) |
| Backend | Go (Golang) |
| Database | SQLite |
| Frontend | html/css/javascript |
| Discord | Discord.js/REST API |
| Hosting | VPS |

## Project Structure

```
wyrdcoin/
|-- node/             # forked Nano node
├── backend/          # Go API server
├── frontend/         # Web wallet
├── discord/          # Discord bot
├── docs/             # Documentation
└── scripts/          # Go utility scripts (dev stack, genesis, dev-send, tests, staging deploy)
```

## Getting Started

For private staging on the NAS, see the [deployment runbook](deploy/README.md).

To run the local wallet stack, initialize and build the bundled node first
(`git submodule update --init --recursive node/nano-node`), and install Go, a C
compiler, and NGINX. Then start all three services with one command from the
repository root:

```bash
go run ./scripts/cmd/dev
```

The launcher runs the dev node, Go backend, and NGINX together; open
[http://localhost:8000](http://localhost:8000) and press Ctrl-C to stop them.
The node data is kept in `node/nano_data/dev`; backend settings are loaded from
`backend/.env` when present. To also start the Discord bot, set
`DISCORD_BOT_TOKEN` in the process environment or `discord/.env`; without a
bot token, the launcher skips it and continues with the wallet services.

To move funds out of the dev genesis account, use `scripts/cmd/dev-send`, which
takes a recipient account ID and an amount in WYRD (1 WYRD = 10^30 raw units, up
to 30 decimal places) and converts it to exact raw units before submitting it:

```bash
go run ./scripts/cmd/dev-send "$RECIPIENT_ACCOUNT" 1.5
```

To bootstrap funds on the private NAS staging or beta deployment, use
`scripts/cmd/staging-send` (select beta with `--network beta`). It sends over a
loopback SSH tunnel after verifying the network identity and genesis key; see
the [deployment runbook](deploy/README.md).

```bash
# Clone and setup
git clone <repo>
cd wyrdcoin

# Backend setup
cd backend
go mod download

# Discord bot setup
cd discord
npm install
```

---
