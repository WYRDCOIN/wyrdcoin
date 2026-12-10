# Can sends be rejected? Findings and implications

Investigation of whether outgoing sends (transfers, and by extension claims) can be
rejected, what the concrete rejection causes and statuses are, and what the
application does when submission is rejected or its outcome is uncertain.

Sources: backend Go code (`backend/internal/blockchain`, `backend/internal/services`,
`backend/handlers`), frontend (`frontend/public/send.mjs`, `frontend/public/claim-api.mjs`),
bundled node source (`node/nano-node/nano/...`), `backend/docs/api.md`, and the
backend/frontend test suites.

## Short answer

Yes. A send can be rejected at three distinct points, and there is also a fourth
state — accepted by the node but not yet confirmed — plus genuinely uncertain
outcomes. The three rejection points are:

1. **Backend validation (pre-broadcast).** Deterministic application-level
   rejection before anything reaches the node. Mapped to `400`/`409` with
   actionable messages.
2. **Node RPC rejection (pre-acceptance).** The node's `process` action refuses
   the block synchronously and returns `{"error": "..."}` (HTTP 200 with an
   error field, surfaced by the backend as `blockchain.RPCError`). Causes
   include bad signature, insufficient work, fork, negative spend, and more.
3. **Async node-side drop.** The node queues a locally-submitted block and a
   later stage rejects it (e.g. insufficient work at ledger-apply time, or the
   block losing a fork election). The RPC already returned success, so the
   application can only discover this by polling `block_confirmed`/history.

State 4: **accepted/unconfirmed** — the node returned a hash (block added to
the local ledger, `block_status::progress`), but confirmation requires
representative votes and quorum. State 5: **uncertain** — transport failure,
timeout, or lost response after the node may have accepted.

## 1. Backend pre-broadcast rejection

Transfer submission is two-phase: `POST /wallet/{accountId}/transfer/prepare`
stores a short-lived, single-use intent and returns an unsigned block template;
`POST /wallet/{accountId}/transfer` submits signature + work.

Rejections at prepare (`TransferService.PrepareTransfer`,
`backend/internal/services/transfer_intents.go`):

- Invalid recipient address or non-positive/non-numeric amount → `400`.
- Account not owned by the authenticated user → `400`
  ("account does not belong to authenticated user").
- Sender account unopened on this network (`account_info` → "account not
  found") → `400` with `ErrSenderUnopened` text
  ("the sending account has not received funds on this network").
- Insufficient balance → `400`.
- Empty frontier / node errors / intent-storage errors → `500`.

Rejections at submit (`TransferService.SubmitPreparedTransfer`):

- Transfer ID missing, expired (5-minute TTL), already consumed, or bound to a
  different user/account → `409` (`ErrTransferIntentUnavailable`).
- Account frontier changed since prepare (e.g. a concurrent send moved the
  frontier) → `400` "transfer intent is stale; account frontier changed".
- Balance changed for the same frontier → `400` "transfer intent is stale;
  account balance changed".
- Node RPC failure during submission → wrapped as `send transfer: ...` and,
  because it does not match the `isTransferInputError` patterns in
  `backend/handlers/transfer_handler.go`, returned as `500` with a generic
  message (internal details are not leaked; see
  `TestTransferHandlerMapsServiceErrors`).

Key design point: the intent is **consumed (single-use) before** the block is
sent to the node (`transferIntents().consume` runs before `SendTransaction`).
So a node-level rejection of a submitted transfer cannot be retried with the
same intent; the client must prepare a fresh one. This prevents double
submission but means rejection handling always requires a new prepare.

Note the asymmetry with claims: `SubmitPreparedClaim`
(`backend/internal/services/claim_intents.go`) explicitly maps node RPC error
messages — "Bad signature" and "Block work is insufficient" → `400`
(`ErrClaimRejected`); "Fork", "Unreceivable", "Gap previous block", "Gap source
block", "Old block" → `409` (`ErrClaimIntentUnavailable`). The transfer path
does **not** do this mapping; node rejections there become `500` (see
§4/§6 implications).

## 2. Node RPC rejection (pre-acceptance)

The backend submits with `{"action":"process","json_block":"true","block":...}`
(synchronously; no `async` and no `force` flags — `Client.SendTransaction`,
`backend/internal/blockchain/transactions.go`). The node handler
`nano::json_handler::process` (`node/nano-node/nano/node/json_handler.cpp`)
rejects before acceptance in these ways:

| Node error message | Cause |
| --- | --- |
| `Block is invalid` | Block JSON fails deserialization (`error_blocks::invalid_block`). |
| `Invalid block balance for given subtype` | `subtype:"send"` where sender balance ≤ new balance (i.e. not actually a spend); also for `receive`/`change`/`epoch` mismatches. |
| `Invalid block subtype` | Unknown `subtype` value. |
| `Invalid previous block for given subtype` | e.g. `open` with non-zero previous, `change` with zero previous. |
| `Gap previous block` | `previous` block not in the ledger (also checked up front for the subtype path). |
| `Block work is less than threshold` | Entry work validation fails (`work.validate_entry` < `threshold_entry`; `error_blocks::work_low`). |
| `Bad signature` | Signature verification failed (`block_status::bad_signature`). |
| `Negative spend` | Spend exceeds account balance (`block_status::negative_spend`). |
| `Balance and amount delta do not match` | Balance/amount inconsistency (`block_status::balance_mismatch`). |
| `Unreceivable` | Source already received / not claimable (`block_status::unreceivable`). |
| `This block cannot follow the previous block` | `block_status::block_position`. |
| `Fork` | Block conflicts with a different block at the same frontier; rejected unless `force=true` (backend never forces). |
| `Block work is insufficient` | Work below the ledger threshold at apply time (`block_status::insufficient_work`). |
| `Old block` | Block already known/old (`block_status::old`). |
| `Gap source block` | Link source missing. |
| `Block attempts to open the burn account` | `opened_burn_account`. |
| `Stopped` | Node is shutting down; blocking add refused. |

Two nuances from the node source:

- **`Gap previous block` is not necessarily a permanent rejection.** When
  `process_local` returns `gap_previous`, the block processor stores the block
  in the `unchecked` table (`block_processor.cpp`, `unchecked.put`) and it can
  be applied later when the missing predecessor arrives. The RPC still returns
  the error to the caller. So a "rejection" here does not strictly guarantee
  the block will never confirm.
- **`Fork` blocks are dropped** (no `force`), so a forked send is genuinely
  not applied; the winner of the fork election confirms instead.

Work thresholds: the fork uses per-network thresholds (`publish_beta` in
`nano/lib/constants.cpp`: entry/min `0xffffe00000000000` for beta). Prepare
returns `work_threshold` from the node's `active_difficulty`
(`network_minimum`), and the browser generates work against that threshold;
work below threshold is rejected by the node with `Block work is insufficient`
or `Block work is less than threshold`.

## 3. Accepted but unconfirmed

When the node accepts, `process` returns the block hash immediately
(`block_status::progress` → `response_l.put("hash", ...)`). Acceptance is
**not** confirmation:

- Confirmation requires representative votes and quorum. On the beta network
  the genesis account is the representative and the node must run with
  `--enable_voting` or nothing confirms (`docs/NETWORK_FORK.md`).
- The node exposes `block_confirmed`; the backend has
  `Client.GetTransactionStatus` (`backend/internal/blockchain/transactions.go`)
  which treats `"Block not found"` as "known-unconfirmed" (nil `Confirmed`).
  The transfer send path does not poll it — it records the hash and returns
  `200 {"hash": ...}`. Confirmation status is observed later via account
  history (`confirmed: "true"/"false"` per entry) and the frontend labels it
  Confirmed/Unconfirmed.
- `backend/docs/api.md` states this explicitly: a `200` hash "means the node
  accepted the claim, not that it is confirmed", and the same applies to
  transfers ("The hash is returned by Nano RPC and recorded in the user's
  transaction history").
- The frontend reinforces the distinction: after acceptance it refreshes
  balance and, for funded sends, comments "Acceptance is not confirmation.
  Wait for the dashboard's confirmed balance rather than treating the last
  accepted claim as spendable" (`send.mjs`, `fundTransfer`).

## 4. Uncertain outcomes

- **Transport/timeout.** The backend RPC client has a 10s default timeout
  (`defaultRPCTimeout`, `backend/internal/blockchain/client.go`); a node that
  is down, slow, or unreachable yields an error → `500`. The block may or may
  not have been submitted; the outcome is unknown.
- **Lost response after acceptance.** If the node accepted but the response
  was lost (or the backend crashed between `SendTransaction` and
  `RecordTransaction`), the client sees `500` while the send may later
  confirm. `TestTransferServiceRecordFailureReturnsSubmittedHash` covers the
  record-failure case: the submitted hash is returned alongside the error so
  callers can still learn the reference. `api.md`: "If node submission
  succeeds but database recording fails, the API reports an internal error;
  check on-chain status before retrying."
- **Async drop after acceptance.** Blocks accepted by `process` can still fail
  later (e.g. `insufficient_work` at ledger apply, losing a fork election, or
  being rolled back). Only on-chain polling (`block_confirmed`, history)
  reveals this.
- **Client-side timeout during submit.** The frontend wraps submission with
  `SUBMIT_TIMEOUT_MS = 30_000` and explicitly stops treating expiry/cancel as
  an undo once the POST starts ("Once the POST starts, expiry and cancellation
  must not imply it was undone", `send.mjs`).

## 5. What the application does on rejection / uncertainty

Frontend (`send.mjs` `submitTransfer` error handling):

| Backend response | Frontend behavior |
| --- | --- |
| `200` + valid hash | "Transfer accepted. Reference: `<hash>`." Refresh balance; auto-claim queue anchored to the accepted send. Accepted ≠ confirmed. |
| `409` | "Transfer expired or is no longer valid. Try again." (prepare a new intent). |
| `400` + `/transfer intent is stale/` | "Wallet changed. Reload before sending again." + force reload. |
| `400` (other) | "Transfer rejected. Try again." |
| `429` | Rate-limited message. |
| Anything else (incl. `5xx`, network errors) | "Transfer status unknown. Reload and check your balance and transaction history before sending again." + force reload. |

Claims use the same conservative rule: `claimOutcomeUnknown` treats any status
outside `{400, 401, 404, 409, 429}` as unknown (`claim-api.mjs`).

The API contract (`backend/docs/api.md`) instructs integrators: "If the result
is unknown (for example, a lost response or server error), refresh balance,
incoming transfers, and history before making a new attempt. **Never
automatically resubmit.**" The single-use intent design enforces this server
side as well: a consumed intent cannot be replayed.

## 6. Practical implications

1. **Most deterministic rejections are handled well, except node-level ones on
   the transfer path.** Bad signature, insufficient work, or fork rejections
   from the node are definitive (the send did not happen and cannot confirm),
   but the transfer path surfaces them as `500`, which the frontend renders as
   "Transfer status unknown". The claim path already maps these messages to
   `400`/`409`. Mapping the same node error messages in
   `SubmitPreparedTransfer`/`writeTransferServiceError` would let the transfer
   UI say "rejected, try again" instead of forcing a full reload-and-check
   cycle. This is a candidate improvement, not current behavior.
2. **Uncertainty is handled conservatively and correctly.** Unknown outcomes
   never trigger automatic resubmission; the intent is consumed before
   submission, and the UI forces a balance/history re-check. This is the right
   default for a chain where `process` success only means local acceptance.
3. **Confirmation is a separate, slower guarantee.** On a minimal beta
   network with a single genesis representative, an accepted-but-unconfirmed
   send stays unconfirmed if that node is not voting or the rep is offline.
   Users should not treat "accepted" as settled; history's confirmed flag and
   `block_confirmed` are the source of truth.
4. **`Gap previous block` is ambiguous.** It is returned as an RPC error, yet
   the node retains the block in `unchecked` and may apply it later. Treating
   it as a hard rejection (as the claim path's `409` mapping does) is safe
   only because the intent is consumed and the UI tells users to re-check
   state; a future poller should not assume the hash is lost forever.
5. **Stale-intent races are pre-empted, not resolved by the node.** The
   backend re-reads frontier and balance at submit time and rejects with
   `400` before broadcasting, so concurrent sends from the same account
   usually fail cleanly at the backend rather than as a node `Fork`. A node
   `Fork` can still occur in the window between that check and submission.

## 7. UX implications: rejecting incoming transactions, and whether manual accept is busywork

This section applies the findings above to the incoming-claim flow: whether it
makes sense to let users reject incoming transactions, and whether the current
manual accept process is useful or busywork.

### What "accept" actually is

Accepting an incoming transfer is the only protocol-level action a recipient
can take on a send. `GET /wallet/{accountId}/incoming` lists confirmed
**unclaimed** transfers only (`receivable` RPC with `include_only_confirmed`,
`backend/internal/blockchain/incoming.go` `GetIncoming`); the wallet reports
them separately from the spendable balance (`account_balance` with
`include_only_confirmed` returns `balance` + `receivable`, `GetAccountFunds`).
Accepting means preparing a one-time claim intent and signing a `state`/`receive`
block that extends the account's frontier (`ClaimTemplate`,
`backend/internal/services/claim_intents.go`); the server rechecks the frontier,
representative, claimable source, and amount arithmetic before submitting, and
the node verifies the signature (`SubmitPreparedClaim`). Until that receive
block exists and confirms, the funds are confirmed but not spendable — an
unopened account shows `balance: "0"` with `incoming > 0` (`backend/docs/api.md`).
Only the key holder can produce that block: signing happens locally in a worker
(`claim-queue.mjs` `drain`), and the server "never accepts the key, passphrase,
or a replacement block" (`api.md`, claim submission).

So acceptance is not optional ceremony. It is the step that converts received
funds into spendable funds. It cannot be removed from the product without
making received funds permanently unspendable.

### Can a user reject an incoming transaction?

Not in any meaningful sense. The findings above show rejection only exists on
the **outbound** path (backend validation, node `process` RPC, async drop).
There is no inbound equivalent:

- The sender's block is already on the ledger the moment they broadcast it. Its
  confirmation depends on network votes, not the recipient. No recipient-side
  action — and no RPC the backend could call — can refuse, cancel, or reverse
  a confirmed send to an account (`node/nano-node/nano/node/json_handler.cpp`
  offers no such action; the claim path is the only recipient-initiated
  operation).
- The recipient's only real choice is **claim or ignore**. Ignoring is safe and
  indefinite: the transfer stays in the receivable list (`GetIncoming` keeps
  returning it; nothing expires), the funds are not spendable by anyone else
  (spending requires the user's own receive block), and the user can claim later
  or never. There is no penalty for not accepting.
- A "reject" button could therefore only be cosmetic. Worse, it would be
  misleading: users would reasonably expect rejection to remove the funds,
  return them to the sender, or at least change the balance. None of those are
  possible. It would also collide with the existing failure handling — a
  duplicate accept from another device surfaces as `Unreceivable` → `409`
  (`ErrClaimIntentUnavailable` mapping), and accepted-but-unconfirmed states
  are already reconciled by polling; a rejection affordance would have no
  coherent place in either flow.

Spam/dust is already filtered by economics rather than by a reject control:
the sender pays to broadcast, the recipient pays PoW work and a passphrase
unlock to accept, and ignoring costs nothing.

### Is the manual accept process busywork?

Partly, and the product already knows it. The friction per manual accept is
real: fetch incoming → prepare intent → passphrase unlock → sign → generate
work → submit, per transfer. But the design already provides the relief valves:

- **"Accept all"** batches the queue under a single unlock (`claim-queue.mjs`
  `requestClaim`/`drain` loops until the incoming list is empty).
- **The `auto_claim` preference** ("Automatically accept while the wallet is
  unlocked", `copy.mjs`, `wallet-preferences.mjs`) polls every 15s and drains
  claims without re-prompting for as long as the wallet stays unlocked
  (`pollMs = 15_000`; the unlock session lasts up to 7 days, `walletUnlockMs`, so
  a single passphrase can cover a long auto-claim window; the separate 60s
  `unlockAttemptMs` timer only bounds the unlock attempt itself). Critically, the
  preference "does not unlock a wallet or authorize the backend to claim funds"
  (`api.md`) — the passphrase unlock remains the authorization gate.
- **After a send**, claims are auto-anchored when auto-claim is enabled
  (`send.mjs` calls `claimQueue.afterSend`).

So for a user who accepts most of what arrives, per-transfer manual accept is
busywork, and the auto-claim preference is the intended answer. The manual path
retains genuine value as the **selective** path: reviewing an unknown sender,
deciding not to claim unwanted sends, and controlling how much PoW work and
history churn is spent. Note two limits on that selectivity worth knowing:
the incoming list is ordered by reference hash, not time (`api.md`: "Transfers
are ordered by reference"), so recency is hard to judge; and auto-claim accepts
*everything* arriving during the unlock window, dust included.

The risk profile of accepting is also low, which matters for this judgment:
signing a receive block cannot move funds anywhere — it only credits the
account. The worst outcome of a mistaken accept is a publicly recorded receipt
plus PoW work. The dangerous operation in this app is the **send**, which is
exactly why the send path is heavily gated (confirmation prompt, single-use
intents, conservative unknown-outcome handling) while accept is comparatively
light.

### Recommendations

1. **Do not add a reject/decline action for incoming transactions.** The ledger
   offers no rejection semantics, and any UI implying one would misrepresent
   what happens to the funds.
2. **If the motivation is list noise (dust, unwanted sends), consider a
   local-only "hide" instead.** It would affect only this device's display of
   the incoming list, must be labeled clearly (hiding does not remove funds;
   they remain claimable and on-chain), and must never be framed as a rejection
   or refund.
3. **Keep manual accept as the selective path; treat auto-claim as the
   low-friction default for active users.** It is already opt-in for good
   reason: auto-claim accepts everything arriving during an unlock window, and
   users should choose that trade-off knowingly. Don't add further
   per-transfer confirmation prompts on top of the existing unlock gating.
4. **State the two safety facts in the UI copy**, where accept/ignore decisions
   are made: ignoring an incoming transfer is safe and indefinite (funds are
   never lost, never spendable by others, claimable later), and accepting can
   never send funds anywhere — it only makes received funds spendable.
5. **Never offer reject or undo once a submission has started.** This matches
   the existing rules: `send.mjs` stops treating expiry/cancel as an undo once
   the POST starts, `claimOutcomeUnknown` forces reconciliation for unknown
   outcomes, and `api.md` says "Never automatically resubmit." A rejection
   affordance would have to respect the same unknown-outcome reconciliation and
   would likely be wrong more often than right.
6. **If a user genuinely wants to "not take" funds from a specific sender, the
   only on-chain equivalent is sending them back after claiming.** That is a
   transfer with all of its confirmation semantics (accepted ≠ confirmed, per
   §3), and the UI should label it as a send, not as a rejection.

## Validation

- Backend tests pass for the transfer/claim/send paths analyzed:
  `go test ./internal/services/ ./internal/blockchain/ ./handlers/ -run
  "Transfer|SendTransaction|Claim"` (all `ok`).
- Error-mapping behavior verified in `TestTransferHandlerMapsServiceErrors`
  (stale → 400, unavailable intent → 409, node failure → 500 without leaking
  internals) and `TestSubmitPreparedTransferRejectsAndDeletesExpiredIntent`,
  `TestTransferIntentRejectsWrongUserAccountAndStaleFrontier`,
  `TestTransferServiceRecordFailureReturnsSubmittedHash`.
- Node-side rejection causes verified against
  `node/nano-node/nano/node/json_handler.cpp` (`process`),
  `node/nano-node/nano/lib/errors.cpp` (message strings),
  `node/nano-node/nano/node/block_processor.cpp` (unchecked/fork handling),
  and `node/nano-node/nano/secure/ledger_processor.cpp` (status conditions).