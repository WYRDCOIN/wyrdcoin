# Backend API Contract

This document records the public HTTP and JSON contract for the WYRDCOIN backend. Treat field names, types, pagination behavior, and status codes as compatibility-sensitive. Update this document and corresponding tests when making an intentional API change.

## Nano terminology and identifiers

Nano distinguishes a **wallet** (a key store managed by the node's built-in wallet RPC) from an **account** (a public Nano address derived from a key). A wallet may manage multiple accounts; transactions are sent to an account address, not a node wallet ID or WYRDCOIN database ID. The built-in node wallet RPC is intended for development/testing, not production key management. This application currently associates one Nano account address with each WYRDCOIN user, but the API represents that account inside an `accounts` array so clients can support multiple accounts per user without a response-shape redesign. Every `id` exposed in that array is the Nano account address usable as a recipient for a transfer.

The current configured address is `users.nano_account`. Do not expose Nano private keys, seeds, node wallet IDs, or internal database IDs in wallet responses.

## Conventions

- JSON responses use `Content-Type: application/json`.
- Authenticated routes require a valid WYRDCOIN session, supplied as `Authorization: Bearer <session-token>` or the `wyrdcoin_session` cookie.
- The API does not return internal database IDs unless explicitly documented.
- Nano amounts and balances are decimal strings in raw units. Clients should preserve them as strings; converting to JavaScript numbers can lose precision. Account addresses (Nano `nano_...` values) are the public identifiers used to receive/send funds.
- Error response shape is `{ "message": "..." }`. Unknown/internal errors return a generic message rather than exposing implementation details.

## Wallet overview

`GET /wallet`

Returns the signed-in user's Nano accounts and current raw balances. The current backend returns one account per user; the array shape intentionally supports multiple accounts in the future.

### Success — `200 OK`

```json
{
  "accounts": [
    {
      "id": "nano_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpi00000000",
      "balance": "1234567890000000000000000000000"
    }
  ]
}
```

`accounts` is an array and may contain one or more accounts. These are Nano accounts, not node wallet containers. `id` is the public Nano account address (`nano_...`), suitable as the destination account for a send; it is not the internal WYRDCOIN user ID or a Nano node wallet ID. Both fields are strings. `balance` is the raw-unit amount reported by the Nano node.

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
  "account": "nano_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpi00000000",
  "history": [
    {
      "account": "nano_...",
      "amount": "1000000000000000000000000000000",
      "timestamp": "1710000000",
      "confirmed": "true"
    }
  ],
  "next": "opaque-node-cursor"
}
```

`account` at the top level is the public Nano address whose history is shown. Each history entry contains only `account` (the counterparty account), `amount` (raw units), `timestamp` (Nano's local block timestamp as a Unix-seconds string), and `confirmed` (a string boolean supplied by the node; it may be empty on older node versions). An empty page is represented by `"history": []`. Nano's `type` and `subtype` are not included: they often duplicate send/receive classification, and direction can be inferred from the viewed account and whether that entry's account is the counterparty; we can add an explicit direction later if the UI needs it. `next` is Nano's block-hash cursor for continuing toward older history, exposed with conventional forward-pagination naming; it is empty when there is no additional page. The cursor is an inclusive Nano `head`, but the API removes that boundary block from the following page because it was already present on the preceding page. Response fields and types are compatibility-sensitive.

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

The UI is expected to provide a send form. The transfer route is planned as `POST /wallet/transfer`; it is not yet implemented. Its request/response schema must be documented here before the route is exposed so recipient-address validation, amount units, idempotency, and transaction status semantics are agreed upon.
