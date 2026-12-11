# Backend API Contract

This document records the public HTTP and JSON contract for the WYRDCOIN backend. Treat field names, types, pagination behavior, and status codes as compatibility-sensitive. Update this document and corresponding tests when making an intentional API change.

## Wallet and account identifiers

An **account** is a public WYRDCOIN address derived from a signing key. A wallet currently manages one account, but the API uses an `accounts` array to allow multiple accounts later. Send funds to an account address, not a user ID. Wallet responses do not expose private keys, seeds, node wallet IDs, or internal database IDs.

Balances for any address are public ledger data. The authenticated wallet routes only answer balance questions about accounts the signed-in user owns; the only public balance surface is the Discord-ID-keyed lookup below. See [`docs/BALANCE_PRIVACY.md`](../../docs/BALANCE_PRIVACY.md) for the full privacy picture.

## Conventions

- Endpoint paths below are relative to the public `/api` prefix. For example, the wallet overview is `GET /api/wallet` through NGINX. The private Go listener receives `GET /wallet`.
- JSON responses use `Content-Type: application/json`.
- NGINX limits `/api/` per client IP to one request per second with an immediate burst of up to 60 requests. Requests over the limit receive `429 Too Many Requests` and `Retry-After: 1`.
- Authenticated routes require the `wyrdcoin_session` HttpOnly cookie. The browser sends it automatically on same-origin requests. The API does not accept bearer headers for WYRDCOIN sessions.
- Browser clients should use same-origin URLs. Cross-origin cookie-authenticated writes are rejected with `403 Forbidden`. If using a reverse proxy, preserve the public `Host` header for browsers that send `Origin` but not `Sec-Fetch-Site`.
- The API does not return internal database IDs unless explicitly documented.
- Amounts and balances are decimal strings in raw units. Clients should preserve them as strings; converting to JavaScript numbers can lose precision. Account addresses start with `wyrd_` and are the public identifiers used to receive and send funds.
- Error response shape is `{ "message": "..." }`. Unknown/internal errors return a generic message rather than exposing implementation details.

## Discord sign-in

Start sign-in at `GET /api/auth/login`. On success, the callback sets an HttpOnly session cookie and returns `303 See Other` to `/` if the request explicitly prefers `text/html`. API clients that prefer `application/json`, or send no specific preference, continue to receive `200 OK` with a JSON profile and expiry. `POST /api/auth/logout` invalidates the session and returns `204 No Content`.

## User account lookup

`GET /api/users/{discordId}/account` is public and unauthenticated. It returns the public account address for a Discord user ID so external clients (for example, the Discord bot) can resolve a send destination.

### Success — `200 OK`

```json
{"account":"wyrd_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo"}
```

## User balance lookup

`GET /api/users/{discordId}/balance` is public and unauthenticated. Balances are public ledger data (see [`docs/BALANCE_PRIVACY.md`](../../docs/BALANCE_PRIVACY.md)), so this endpoint exists for trusted service clients such as the Discord bot to answer balance queries for a Discord user without direct node access. It resolves the Discord ID to the user's registered account and returns that account's confirmed amounts.

### Success — `200 OK`

```json
{"account":"wyrd_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo","balance":"1234567890000000000000000000000","incoming":"40","total":"12345678900000000000000000000040"}
```

All amounts are decimal strings in raw units, with the same meanings as the wallet overview: `balance` is the confirmed spendable amount, `incoming` is the confirmed unclaimed incoming amount, and `total` is their exact integer sum. No other user fields are returned, and responses are not cached.

A Discord user ID that is not registered, or is registered but has no account assigned yet, returns `404 Not Found` with the usual error shape. Other methods return `405 Method Not Allowed`; unavailable dependencies return `503 Service Unavailable`. This endpoint is subject to the per-IP rate limit documented for `/api/`; callers should not poll it in a loop.

`account` is the public WYRDCOIN address (`wyrd_...`), suitable as the destination for a send. Responses are not cached and expose no other user fields. A Discord user ID that is not registered, or is registered but has no account assigned yet, returns `404 Not Found` with the usual error shape. Other methods return `405 Method Not Allowed`; unavailable dependencies return `503 Service Unavailable`. This endpoint is subject to the per-IP rate limit documented for `/api/`.

## Wallet enrollment

These routes require the user's session cookie and are not cacheable. The two POST routes also use the same-origin protection applied to other cookie-authenticated writes.

- `GET /api/wallet/enrollment` returns `200` with `account_id` (an empty string if unassigned) and `encrypted_key` if a backup exists. An existing account without a backup is not eligible for replacement.
- `POST /api/wallet/enrollment/challenge` returns `200` with `challenge` (32 random bytes, standard Base64) and `expires_at` (UTC timestamp, five-minute lifetime). Issuing a new challenge replaces the previous one for this user. An already assigned user gets `409`.
- `POST /api/wallet/enrollment` takes `account_id`, `challenge`, `proof`, and `encrypted_key`. The proof is a detached 64-byte signature in standard Base64 over the UTF-8 bytes of `wyrdcoin:wallet-enrollment:v1`, one zero byte, and the 32 raw challenge bytes, in that order. The request uses the canonical public account ID. The `encrypted_key` object has `version` (`1`) and Base64 fields `salt` (16 bytes), `nonce` (12 bytes), and `ciphertext` (48 bytes including the authentication tag).

Enrollment returns `204` after consuming the challenge and saving the public account and encrypted backup in one transaction. A malformed request or invalid proof returns `400`; an expired, replaced, or already used challenge, or an already assigned account, returns `409`. After a lost response, read enrollment status before retrying. The server never receives or checks the wallet passphrase or plaintext key; the browser checks that the decrypted key actually matches the account before signing. Rolling back the enrollment database migration drops encrypted backups; back up the database before attempting a rollback.

## Health check

`GET /health` is unauthenticated. It pings SQLite and checks the ledger node in parallel with a shared two-second timeout. Both dependencies must pass for `200 OK`:

```json
{"status":"ok","database":"ok","node":"ok"}
```

If either check fails or times out, the endpoint returns `503 Service Unavailable`. For example, if the node is unreachable:

```json
{"status":"unavailable","database":"ok","node":"unavailable"}
```

Responses are not cached and do not expose internal error details. Other methods return `405 Method Not Allowed`.

## Wallet overview

`GET /wallet`

Returns the signed-in user's accounts and current raw balances. The current backend returns one account per user; the array shape intentionally supports multiple accounts in the future.

### Success — `200 OK`

```json
{
  "accounts": [
    {
      "id": "wyrd_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo",
      "balance": "1234567890000000000000000000000",
      "incoming": "40",
      "total": "1234567890000000000000000000040"
    }
  ]
}
```

`accounts` is an array and may contain one or more accounts. `id` is the public WYRDCOIN account address (`wyrd_...`), suitable as the destination for a send; it is not a user ID. All fields are strings. `balance` is the confirmed spendable amount; `incoming` is the confirmed amount still available to claim, even for an unopened account whose `balance` is `"0"`. Both amounts are raw units from the same read. The server calculates `total` by adding them with exact integer arithmetic. Display `total` as total funds, but use only `balance` as the spendable amount. If either amount is unavailable, the read fails rather than treating an unknown amount as zero.

## Incoming transfers

`GET /wallet/{accountId}/incoming`

Returns confirmed unclaimed transfers only, separately from transaction history. The caller must be signed in and own `accountId`; an unowned account returns `404 Not Found`. `count` defaults to 20 and must be between 1 and 100, and an invalid count or cursor returns `400 Bad Request`.

```json
{
  "account": "<recipient account ID>",
  "incoming": [{"reference": "<source transaction reference>", "sender": "<sender account ID>", "amount": "40"}],
  "next": ""
}
```

`sender` is omitted if unavailable; `amount` is a decimal string in raw units. An empty list is `[]`, not an error. Transfers are ordered by reference. Pass `next` back unchanged for the same account; an empty `next` means there is no further page. Pages reflect the current list, not a snapshot: restart from the first page after confirmations or claims change the list.

### Wallet preferences

`GET /wallet/preferences` returns `{"auto_claim": false}` by default for the signed-in user. `PUT /wallet/preferences` accepts only a Boolean `auto_claim` field and returns `204 No Content` on success. The preference is saved per user. Enabling it does not unlock a wallet or authorize the backend to claim funds.

### Prepare a claim

`POST /wallet/{accountId}/claim/prepare`

Send only `{"reference":"<source transaction reference>"}`. The caller must own `accountId`. The server checks that the source is confirmed and still claimable by that account, and reads its amount from the ledger. Invalid references return `400 Bad Request`, unowned accounts return `404 Not Found`, and sources that are no longer claimable return `409 Conflict`. The node must be able to report the source destination and amount; preparation fails closed if it cannot.

The response contains an opaque `claim_id`, its `expires_at`, the exact decimal `amount`, the ledger snapshot's `previous` and `representative`, `work_root`, `work_threshold`, and the unsigned `block`. An opened account keeps its current representative and uses its frontier as both predecessor and work root. A first claim uses `NANO_DEFAULT_REPRESENTATIVE` when configured (the beta deployment defaults this to the beta genesis account); otherwise it represents itself. It uses a zero predecessor and the recipient's public key as the work root. The threshold is the configured node's base difficulty (`network_minimum`), a conservative maximum valid for both earlier and upgraded receive blocks; it is not the advertised receive minimum. Changing this default does not alter representatives for accounts that are already open.

Preparation does not publish anything. The browser reviews one incoming transfer, unlocks the encrypted key and signs locally, and generates work in a worker.

### Submit a claim

`POST /wallet/{accountId}/claim`

Send only `{"claim_id":"<prepared ID>","signature":"<hex signature>","work":"<hex work>"}`. The server consumes the one-time intent scoped to the signed-in user and account, rechecks the recipient's frontier (or that the account is still unopened) and the confirmed, claimable source, and submits the stored block. The server never accepts the key, passphrase, or a replacement block.

`200 OK` with `{"hash":"<transaction reference>"}` means the node accepted the claim, not that it is confirmed. Refresh wallet funds and incoming transfers; use transaction history to check confirmation. Invalid input or rejected signature/work returns `400 Bad Request`; an unowned account returns `404 Not Found`. An invalid, expired, used, or stale intent or an unavailable source returns `409 Conflict`: refresh and prepare a fresh claim. If the result is unknown (for example, a lost response or server error), refresh balance, incoming transfers, and history before making a new attempt. Never automatically resubmit.

### Representative status

`GET /wallet/{accountId}/representative/status`

Returns `{"open":true,"current_representative":"...","default_representative":"...","is_default":false}` for an open account. If the account is unopened, `open` is false and no current representative is returned. `default_representative` is omitted when the network has no configured default. This read-only endpoint lets clients surface a delegation action only when the account needs one.

### Prepare a representative change

`POST /wallet/{accountId}/representative/prepare`

Send only `{"representative":"<public WYRDCOIN account address>"}`. The authenticated caller must own `accountId`. The server validates that the account is open and the requested representative is a valid account address, then stores a short-lived intent containing the current frontier, balance, representative, and an unsigned state change block. Selecting the current representative is rejected as a no-op.

The response includes an opaque `change_id`, `expires_at`, `previous_representative`, `representative`, `work_root`, `work_threshold`, and unsigned `block`. The client computes work and signs locally with the account owner's unlocked wallet. The backend never receives or stores a private key, passphrase, or caller-supplied replacement block.

### Submit a representative change

`POST /wallet/{accountId}/representative`

Send only `{"change_id":"<prepared ID>","signature":"<hex signature>","work":"<hex work>"}`. The server consumes the one-time intent scoped to the signed-in user and account, rechecks that the account frontier, balance, and current representative still match the prepared snapshot, and submits the stored block with the caller's signature and work.

`200 OK` with `{"hash":"<transaction reference>"}` means the node accepted the change block, not that it is confirmed. Invalid input or rejected signature/work returns `400 Bad Request`; preparation for an unowned account returns `404 Not Found`; invalid, expired, used, mismatched, or stale intents return `409 Conflict`. Refresh transaction history and wallet state to check confirmation. If the result is unknown (for example, a lost response or server error), inspect the account's current representative and history before preparing another change; never automatically resubmit.

## Transaction history

`GET /wallet/{accountId}/history`

Returns on-chain history for the signed-in user's Nano account identified by `accountId`. Use the public Nano address from an `id` in `GET /wallet`; the backend validates that the account belongs to the signed-in user before returning history. The current backend supports one account per user, while the route shape supports multiple accounts in the future.

### Query parameters

| Parameter | Type | Default | Constraints | Meaning |
| --- | --- | --- | --- | --- |
| `count` | integer | `20` | 1–100 inclusive | Maximum entries requested for this page. |
| `next` | string | omitted | 64-character block hash | Exact value of the prior response's `next` field. Omit it for the initial page. |

Nano's `account_history` RPC returns newest-to-oldest entries and a `previous` block hash when more history exists. The API translates Nano's cursor into a `next` field and accepts it as the `next` query parameter to fetch the next page. The backend uses it as Nano's inclusive `head`, then drops that boundary block from the returned page because it was already included on the preceding page. Omit `next` for the initial page; if the response's `next` is empty, there is no next page. Do not invent or modify cursor values. The cursor is specific to the account history chain and must only be used with the same `accountId`. An invalid `count` returns `400 Bad Request`. `accountId` is the public account address returned by `/wallet`, never a database or node wallet ID; an account not owned by the signed-in user returns `404 Not Found`.

### Success — `200 OK`

```json
{
  "account": "wyrd_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo",
  "history": [
    {
      "account": "wyrd_...",
      "amount": "1000000000000000000000000000000",
      "timestamp": "1710000000",
      "confirmed": "true"
    }
  ],
  "next": "opaque-node-cursor"
}
```

`account` at the top level is the public WYRDCOIN address whose history is shown. Each history entry contains only `account` (the counterparty account), `amount` (raw units), `timestamp` (Nano's local block timestamp as a Unix-seconds string), and `confirmed` (a string boolean supplied by the node; it may be empty on older node versions). An empty page is represented by `"history": []`. Nano's `type` and `subtype` are not included: they often duplicate send/receive classification, and direction can be inferred from the viewed account and whether that entry's account is the counterparty; we can add an explicit direction later if the UI needs it. `next` is Nano's block-hash cursor for continuing toward older history, exposed with conventional forward-pagination naming; it is empty when there is no additional page. The cursor is an inclusive Nano `head`, but the API removes that boundary block from the following page because it was already present on the preceding page. Response fields and types are compatibility-sensitive.

## Errors

Errors use this JSON shape:

```json
{
  "message": "authentication required"
}
```

| Status | Meaning |
| --- | --- |
| `400 Bad Request` | Invalid history pagination parameter or missing account ID. |
| `404 Not Found` | The requested account is not owned by the signed-in user. |
| `401 Unauthorized` | Missing/invalid/expired session, or authenticated identity is not associated with an application user. |
| `405 Method Not Allowed` | Unsupported HTTP method; `Allow` identifies the supported method. |
| `500 Internal Server Error` | Unexpected database, service, or Nano RPC failure. The response does not disclose internal error details. |
| `503 Service Unavailable` | Required route dependencies are not configured. |

## Transfers

Transfers use two API calls. Signing and work generation happen locally in the web wallet; the server never receives private keys or seeds. This lets a Discord bot create/prepare a transfer and direct the user to the web wallet to review, compute work, and sign.

### Prepare a transfer

`POST /wallet/{accountId}/transfer/prepare`

The authenticated caller submits the intended recipient and amount. `accountId` must be the public WYRDCOIN address returned by `GET /wallet` and owned by the caller. The server validates the recipient and amount, checks the current on-chain balance, captures the account frontier and representative, computes the post-send balance, and stores a short-lived transfer intent. The response contains the opaque transfer ID and unsigned Nano state block fields. The client computes work for `work_root` using `work_threshold` and signs the block locally.

#### Request

```json
{
  "recipient": "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
  "amount": "1000000000000000000000000000000"
}
```

`amount` is a positive decimal integer in raw units.

#### Success — `200 OK`

```json
{
  "transfer_id": "opaque-short-lived-bearer-token",
  "expires_at": "2026-12-01T12:05:00Z",
  "work_root": "previous-block-hash",
  "work_threshold": "ffc0000000000000",
  "block": {
    "type": "state",
    "account": "wyrd_...",
    "previous": "previous-block-hash",
    "representative": "wyrd_...",
    "balance": "9000000000000000000000000000000",
    "link_as_account": "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
    "subtype": "send"
  }
}
```

The template is authoritative and must not be modified except to add `work` and `signature`. Work is generated locally against `work_root` (the sender's current frontier). `work_threshold` is the configured network's send-work threshold, represented as a 16-character hexadecimal string. Use the threshold from each prepare response, not a hardcoded value. The transfer ID is a 256-bit random bearer token, bound to the authenticated user/account, stored server-side by hash, expires after five minutes, and may be submitted only once. Treat it as a secret.

### Submit a signed transfer

`POST /wallet/{accountId}/transfer`

After computing work and signing the prepared block locally, submit the `transfer_id`, `signature`, and `work`. A send link may additionally supply `send_request_id`, a 1–128 character ASCII identifier containing only letters, digits, `_`, or `-`; omit it for older links. The server retrieves the stored template, confirms the user/account binding and expiry, checks that the account frontier and balance have not changed, then adds signature/work and submits the block to Nano. Client-supplied recipient, amount, frontier, or other block fields are not accepted at this stage. The optional `send_request_id` identifies a short-lived submit-status rendezvous. Register a watcher first with `GET /api/send-requests/{send_request_id}/events` (SSE); this GET establishes the bounded pending entry. IDs must contain 1–128 ASCII letters, digits, `_`, or `-`. Entries expire after three minutes and the in-memory tracker is capped at 10,000 IDs and 100 concurrent watchers per ID; invalid, replayed, or unavailable/capacity-exhausted IDs receive `503 Service Unavailable` before an SSE stream is opened. The endpoint is an opaque-ID bearer capability and is intentionally unauthenticated for external callers; do not use secret or personal information in IDs. A matching accepted submission emits `event: submitted`; a matching submission returning an error emits `event: rejected`. Pre-submit cancellation (including a wallet closed by its user) remains pending and emits `event: timeout` at expiry. IDs cannot be replayed after completion or expiry. These events report backend/Nano submission acceptance only, not ledger confirmation. Tracker state is process-local.

#### Request

```json
{
  "transfer_id": "opaque-short-lived-bearer-token",
  "signature": "client-generated-signature",
  "work": "client-generated-work"
}
```

#### Success — `200 OK`

```json
{
  "hash": "nano-block-hash"
}
```

The hash is returned by Nano RPC and recorded in the user's transaction history. A stale frontier returns `400 Bad Request`; an invalid, expired, consumed, or user/account-mismatched transfer ID returns `409 Conflict`. Clients should prepare a new intent after a stale response. If node submission succeeds but database recording fails, the API reports an internal error; check on-chain status before retrying.

Malformed JSON, missing fields, invalid recipient/amount, or insufficient balance returns `400 Bad Request`. Missing/invalid session or an authenticated identity without a registered application user returns `401 Unauthorized`. Unsupported methods return `405 Method Not Allowed`; unavailable dependencies return `503 Service Unavailable`. Request bodies are limited to 64 KiB.

## Live updates (WebSocket)

`GET /ws` on the private listener, `GET /api/ws` through NGINX. This endpoint upgrades to a WebSocket and pushes live changes to the authenticated user's wallet state. It requires the same `wyrdcoin_session` cookie as the other authenticated routes; unauthenticated handshakes receive `401 Unauthorized` before the upgrade. Browsers are subject to the same-origin check: a handshake with a cross-site `Origin` header receives `403 Forbidden`. Non-browser clients may omit `Origin`.

The server sends no subprotocol negotiation and accepts no application messages. Any message received from the client closes the connection with status 1008 (policy violation). Clients are write-only consumers.

### Message shapes

Every message is a JSON object with a `type` field.

- `snapshot` — sent once immediately after the handshake:
  ```json
  {
    "type": "snapshot",
    "balance": { "id": "wyrd_...", "balance": "100", "incoming": "40", "total": "140" },
    "pending": []
  }
  ```
  `balance` matches the funds fields of the wallet overview. `pending` is an array of pending requests (see below).
- `balance` — sent when the user's balance or incoming amount changes:
  ```json
  { "type": "balance", "balance": { "id": "wyrd_...", "balance": "60", "incoming": "0", "total": "60" } }
  ```
- `pending` — sent when the user's prepared-but-unsubmitted transfer or claim intents change:
  ```json
  {
    "type": "pending",
    "pending": [
      {
        "type": "transfer",
        "account": "wyrd_...",
        "recipient": "wyrd_...",
        "amount": "40",
        "expires_at": "2026-12-09T19:00:00.000000000Z"
      }
    ]
  }
  ```
  Pending requests are transfer intents first, then claim intents, each ordered by expiry. A claim intent uses `"type": "claim"` and carries `source_reference` (the account being claimed from) instead of `recipient`. Intent tokens and hashes are never exposed; only fields the preparing client already knows.
- `error` — sent when the server cannot produce a snapshot (for example the node is unreachable). The message is generic and does not expose internal details:
  ```json
  { "type": "error", "message": "wallet state is unavailable" }
  ```

### Behavior and limits

- State is pushed both when the user's own requests change it and when the periodic refresh (every 5 seconds by default) observes a change, so other clients and out-of-band updates are covered.
- Only changed data is sent: `balance` messages carry just the funds object and `pending` messages just the pending array.
- Each connection buffers up to 32 outbound messages. A client that falls behind is disconnected so it can resync with a fresh `snapshot`.
- The server pings every 54 seconds and closes connections that do not respond within 60 seconds. Clients should handle reconnection and treat the next `snapshot` as authoritative.
- Inbound frame sizes are capped at 512 bytes; the cap exists because the server reads no application data.
