# WYRDCOIN frontend implementation plan

- Build the wallet in the [frontend README](../frontend/README.md) with plain HTML, CSS, and JavaScript.
- Use the [backend API contract](../backend/docs/api.md) and current routes.
- Treat each checkbox as one commit. Check it off when verification passes.
- Display amounts in raw units without adding a unit suffix to field labels. Keep them as decimal strings; never convert them to JavaScript `Number`.
- Keep chain-specific details out of user-facing labels.

## Foundation and read-only wallet

- [x] **1. Serve the wallet pages.**
  - Add `index.html`, `history.html`, and a shared stylesheet under `frontend/public/`.
  - Serve the dashboard at `/` and history at `/history.html` with NGINX on the same origin as the public API.
  - Use `frontend/public/` as the static document root so tests and documentation are not served. Proxy `/api/` to the private Go listener, stripping `/api` so the backend routes stay unchanged. Apply per-client rate limiting in NGINX.
  - Use semantic HTML, visible keyboard focus, and minimal styling. Wrap long account IDs.
  - **Verify:** Both pages and their assets load. `/api/wallet` reaches the API. Neither page scrolls horizontally on a narrow screen.

- [x] **2. Add a shared API client and signed-out state.**
  - Use same-origin `/api/` URLs and the existing HttpOnly session cookie.
  - Handle JSON errors, plain-text errors, empty responses, and network failures.
  - On `401`, clear stale wallet data and show a Discord sign-in link on either page.
  - **Verify:** A missing session shows sign-in. An unavailable backend shows a distinct error with a retry option.

- [x] **3. Return browser sign-ins to the dashboard.**
  - Link sign-in to `/api/auth/login`.
  - After a successful browser callback, redirect to the fixed dashboard URL. Keep the existing JSON response for API clients.
  - Wire sign-out to `POST /api/auth/logout`. Clear visible wallet data on success.
  - **Verify:** A stubbed browser sign-in lands on the dashboard with a working session. API clients still get JSON. Protected reads return `401` after logout.

- [x] **4. Document a reproducible development wallet.** See the [development wallet guide](DEVELOPMENT_WALLET.md).
  - Show how to associate a test Discord identity with a funded development account.
  - Show how to make its matching signing key available locally. Keep credentials out of the repo.
  - Explain how to skip automatic setup and attach the funded fixture. The wallet API errors until an account is configured.
  - Keep this fixture dev-only. It does not exercise self-service provisioning or key recovery.
  - **Verify:** On a fresh dev instance, the documented setup gets an account ID and raw balance from `GET /api/wallet`.

- [x] **4a. Provision an account after first sign-in.**
  - Keep sign-in and wallet custody separate. When a signed-in user has no account, take them through wallet setup before showing the dashboard. Existing users keep their account.
  - Move signing-library selection and known-vector verification ahead of wallet setup. Generate the signing key in the browser and encrypt it there with a key derived from a separate wallet passphrase. Use a reviewed Argon2id implementation with a random salt and versioned parameters, and AES-GCM with a fresh nonce. Authenticate the public account ID and format version with the ciphertext.
  - Use the independently tested version 1 encryption module in `frontend/public/wallet-key.mjs`. Run setup cryptography in a Web Worker to keep the UI responsive.
  - The browser signing adapter in `frontend/public/wallet-signing.mjs` generates keys, derives public account IDs, and signs only domain-separated enrollment challenges. The pinned implementation has been checked against the bundled node's public vectors and native verifier.
  - The [enrollment API](../backend/docs/api.md#wallet-enrollment) binds a short-lived challenge to the signed-in user, verifies proof of control, and saves the public account and encrypted key atomically. It does not accept plaintext keys or passphrases. Connect the browser setup flow to it.
  - Reopen the encrypted backup in the worker and verify that it derives the same public account before saving it. Clear the passphrase fields and terminate the worker. Interactive unlock is part of local signing below.
  - Explain that Discord login grants access to the encrypted backup, not the ability to spend, and cannot recover a forgotten wallet passphrase. Existing accounts without an encrypted key must not be silently replaced.
  - New accounts start unfunded. Distinguish an account that has never received funds from a node error; return a balance of `"0"` and empty history for the former. Do not distribute coins as part of sign-in.
  - **Verify:** First sign-in leads to setup, enrollment yields a public account and exact zero balance, and later sign-ins reuse it. Wrong passphrases and tampered ciphertext fail to unlock. Invalid or replayed proofs cannot change the assignment. Neither plaintext keys nor passphrases leave the browser.

- [x] **5. Render the wallet dashboard.**
  - Use the first account in `GET /api/wallet` for the MVP.
  - Show the full public account ID and exact balance. Include the account ID in the history link.
  - Show loading, no-account, and error states. Don't guess the cause of a generic server error.
  - Leave sends unavailable until the transfer flow is ready.
  - **Verify:** A balance above `Number.MAX_SAFE_INTEGER` displays exactly. Long IDs stay readable. Wallet actions remain disabled after a failed load.

- [x] **6. Render the first history page.**
  - Read the account ID from the history link. Fetch `GET /api/wallet/{accountId}/history`.
  - Show counterparty, amount, timestamp, and confirmation state in server order.
  - Don't guess send or receive direction. Keep unknown confirmation distinct from unconfirmed.
  - Include a link back to the dashboard.
  - **Verify:** Populated and empty histories render. Missing or unowned accounts show an actionable message. Returned values render as text, not HTML.

- [x] **7. Add history pagination.**
  - Add a “Load older transactions” button. Send the exact `next` cursor for the same account.
  - Append entries in order. Disable the button during loading and hide it when there is no next page.
  - On failure, keep the existing entries and cursor so the user can retry.
  - **Verify:** Two pages load without a repeated boundary entry. A failed second page can be retried without losing the first.

## Send flow

The send form now opens the passphrase dialog directly. The dialog shows the exact recipient and amount and is the only confirmation; there is no separate review panel.

- [x] **8. Build the send form and review step.**
  - Collect a recipient account ID and a positive whole-number amount in raw units.
  - Call `POST /api/wallet/{accountId}/transfer/prepare`. Let the server validate the recipient and available funds.
  - Keep the intent in memory. Show the recipient, amount, and expiry for explicit confirmation.
  - Discard the intent on cancel. Leave real submission disabled for now.
  - **Verify:** Invalid input makes no request. Backend validation errors are visible. Canceling never calls the submit endpoint.

- [x] **9. Add local signing.**
  - Extend the pinned browser signing adapter to support reviewed transfer templates. Keep enrollment proofs and transfer signing as separate operations.
  - Fetch the encrypted backup and unlock it in the browser when needed. Derive its public account ID and check that it matches the sender. Keep the unlocked key only in memory for the active wallet page; lock on sign-out, idle timeout, or reload. Leave persistent device unlock for a separate design.
  - Check that the prepared block matches the reviewed sender, recipient, and amount. Compare its post-transfer balance to the dashboard balance minus the reviewed amount, and require a reload if they disagree. Sign the template without changing its fields.
  - Unlock for one attempt in a dedicated worker. Clear the key after signing and terminate the worker on cancellation, timeout, expiry, sign-out, or page exit.
  - Keep signing material out of requests, URLs, browser storage, and logs. Clear the input and release references when finished or canceled.
  - **Verify:** Known signing vectors pass. Wrong keys and mismatched templates are rejected. No signing material leaves the browser.

- [x] **10. Generate transfer work in a Web Worker.**
  - Use the prepared `work_root` and the threshold for the configured network.
  - Keep the form responsive. Stop the worker on cancel or expiry.
  - **Verify:** A known fixture validates the output and the dev node accepts it. Canceling or expiring the intent prevents submission.

- [x] **11. Submit signed transfers and handle failures.**
  - Prevent concurrent submissions after confirmation.
  - Send only `transfer_id`, `signature`, and `work` to `POST /api/wallet/{accountId}/transfer`.
  - On success, show the transaction reference and reload the balance.
  - Require a fresh prepare and authorization after a stale or expired intent.
  - If the response is lost or the server reports an internal error, don't retry automatically. Ask the user to check their balance and history first.
  - **Verify:** Rapid clicks trigger one submit. Success, stale intent, expiry, and uncertain outcomes each show the correct next action.

## Receive flow

A confirmed send makes funds **available to claim**; it does not increase the recipient’s spendable balance. The recipient must sign and publish a separate receive transaction, including for the first claim that opens a new ledger account. Creating a wallet at sign-in does not open that account. This is enforced by the bundled node’s [state-block validation](../node/nano-node/nano/secure/ledger_processor.cpp#L334).

- [x] **11a. Lead with total funds and show what is spendable.**
  - Expose the confirmed, unclaimed incoming total from the same node balance read, including for accounts that have never been opened. Show the **Account ID** above the funds breakdown: **Total funds**, then **Available to spend** and **Incoming**. Calculate the total on the server with exact integer arithmetic and display all amounts in raw units. Never use the combined total to authorize a send, or show an unknown incoming amount as zero.
  - Explain that incoming funds become spendable when the wallet claims them. Keep individual transfers one click away: add an authenticated, account-scoped read of confirmed unclaimed transfers with bounded pagination. Show the source reference, sender when available, and exact amount. Keep unclaimed transfers out of the recipient’s transaction history and distinguish an empty list from a failed read.
  - **Verify:** After a confirmed dev send of `"40"` to a newly enrolled wallet, total funds and incoming both show `"40"`, available to spend stays `"0"`, and history stays empty. Claiming moves the amount from incoming to spendable without changing the total. Another user cannot read that account’s incoming list through the wallet API.

- [x] **11b. Prepare and sign one reviewed claim locally.**
  - Bind a short-lived, one-time receive intent to the signed-in user, recipient account, and selected incoming transaction. The server must verify that the source is confirmed and still claimable by that account, and take the amount from the ledger, not the client.
  - Prepare a template that increases the spendable balance by exactly the incoming amount and references the source send. Preserve the current representative for an opened account; use a documented default representative for a first claim. For an opened account, use the current frontier as the predecessor and work root. For a first claim, use a zero predecessor and the recipient’s public key as the work root.
  - Return the work threshold for the prepared claim. Choose it using the configured network and the effective ledger version (the higher of the recipient’s and source’s versions), or use a documented conservative threshold valid for both. Do not blindly use the node’s advertised receive minimum: the bundled node uses the earlier threshold for pre-upgrade blocks.
  - Use a receive-specific validator that checks the recipient, source reference, exact resulting balance, representative, and work root before signing. Keep each claim independently validated even when several are authorized together. Reuse the local signing and work workers; never send the passphrase or signing key to the server.
  - **Verify:** Wrong keys, changed source or amount, and malformed first-claim templates are rejected. Known fixtures cover both first and subsequent claims. Canceling, signing out, or expiring the intent stops local work and prevents submission.

- [x] **11c. Submit signed claims and refresh the wallet.**
  - Submit only the intent ID, signature, and work. Recheck the recipient’s frontier (or that the account is still unopened) and that the source remains claimable. Consume the intent once and serialize sends and claims from the same page. Stop on stale or expired state; refresh and prepare a new intent before continuing. Require fresh authorization for any affected send.
  - Refresh the incoming list and spendable balance on success, and make the new history entry visible on reload. Distinguish acceptance from confirmation. After an uncertain result, refresh balance, incoming funds, and history before offering a retry; never resubmit automatically.
  - **Verify:** On an isolated dev node, a browser-signed first claim opens the recipient account and credits exactly the incoming amount. A subsequent claim adds to that balance. A replay, wrong recipient signature, or already-claimed source cannot credit funds again.

- [x] **11d. Claim incoming funds with one unlock.**
  - Extend the one-signature unlock to a short, account-scoped in-memory unlock in the dedicated signing worker. Lock when the user stops claiming or disables automatic claiming, on idle or absolute timeout, sign-out, account change, or page exit. Automatic activity must not extend the unlock. Never persist the key or unlock silently at sign-in.
  - Save **Automatically claim incoming funds while this wallet is unlocked** as an explicit per-user preference on the backend. While enabled, confirming one reviewed claim with the passphrase authorizes the remaining incoming funds until the wallet locks. Check for confirmed incoming funds on unlock and periodically while unlocked, without requiring a send, a separate unlock button, or confirmation for each additional transfer.
  - Process claims one at a time, preparing each against the latest account state. Stop preparing or submitting new claims when the wallet locks, the user cancels, or a result is uncertain. An already submitted claim may still complete; refresh before continuing. Show useful progress and leave any remaining amount under **Incoming**.
  - **Verify:** One unlock can claim multiple transfers. New incoming funds are auto-claimed only while the wallet is unlocked and the preference is enabled. Lock, cancel, timeout, and sign-out stop the queue; an uncertain response does not trigger an automatic retry.

- [x] **11e. Reuse the send unlock for claims.**
  - If the spendable amount covers the send, submit the authorized send first. Once the node accepts it and the updated account state is available, process incoming claims while still unlocked if automatic acceptance is enabled. Do not make the send wait for unrelated claims or start claims after an uncertain send response.
  - If incoming funds could cover a shortfall, the passphrase dialog asks for approval to accept enough incoming funds and then send the exact displayed amount to the displayed recipient. Wait for the funds to become spendable, prepare and validate the send against the updated balance and frontier, and use the same unlock to submit without another prompt. If total funds cannot cover the send, show insufficient funds without prompting for a passphrase.
  - **Verify:** A fully funded send goes first. A send that depends on incoming funds requires only one prompt and never submits before the funds are spendable. Canceling, locking the wallet, or a stale or uncertain result stops the flow before submission.

## Release verification

- [ ] **12. Add a browser smoke test and update setup docs.**
  - Test sign-in, the total and spendable breakdown, history navigation and pagination, batch claims from one unlock, both send paths, and session expiry.
  - Use stubs for deterministic checks. Use a funded dev-only sender and a newly enrolled recipient to verify real local signing for sends and first and subsequent claims. Confirm incoming funds are visible in the total but not spendable before the claim. Never use real funds in tests.
  - Check keyboard navigation, narrow layouts, and readable status and error messages.
  - Update `frontend/README.md` and the root setup instructions. Include same-origin run steps, test steps, and the provisioning limitation. Note that serving the frontend does not require `npm install`.
  - **Verify:** A second developer can follow the docs, run the wallet, and complete the smoke test.
