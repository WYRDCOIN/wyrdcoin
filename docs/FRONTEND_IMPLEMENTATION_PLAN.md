# WYRDCOIN frontend implementation plan

- Build the wallet in the [frontend README](../frontend/README.md) with plain HTML, CSS, and JavaScript.
- Use the [backend API contract](../backend/docs/api.md) and current routes.
- Treat each checkbox as one commit. Check it off when verification passes.
- Label amounts as **raw units**. Keep them as decimal strings; never convert them to JavaScript `Number`.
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

- [ ] **11. Submit signed transfers and handle failures.**
  - Prevent concurrent submissions after confirmation.
  - Send only `transfer_id`, `signature`, and `work` to `POST /api/wallet/{accountId}/transfer`.
  - On success, show the transaction reference and reload the balance.
  - Require a fresh prepare and review after a stale or expired intent.
  - If the response is lost or the server reports an internal error, don't retry automatically. Ask the user to check their balance and history first.
  - **Verify:** Rapid clicks trigger one submit. Success, stale intent, expiry, and uncertain outcomes each show the correct next action.

## Release verification

- [ ] **12. Add a browser smoke test and update setup docs.**
  - Test sign-in, dashboard, history navigation and pagination, a successful send, and session expiry.
  - Use stubs for deterministic checks. Use a funded dev-only account for a real local-signing send. Never use real funds in tests.
  - Check keyboard navigation, narrow layouts, and readable status and error messages.
  - Update `frontend/README.md` and the root setup instructions. Include same-origin run steps, test steps, and the provisioning limitation. Note that serving the frontend does not require `npm install`.
  - **Verify:** A second developer can follow the docs, run the wallet, and complete the smoke test.
