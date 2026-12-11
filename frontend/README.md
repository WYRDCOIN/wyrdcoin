# WYRDCOIN frontend

It consists of simple html/css/js with no framework. The UI follows a brutalist approach with mostly text and minimal styling.

The dashboard shows your exact balance, public account ID, and wallet lock state, and links to transaction history. In **Incoming transfers**, use the single **Unlock wallet to accept funds** action (labeled **Accept funds** while the wallet is already unlocked) to unlock the wallet and accept all pending incoming transfers. Incoming transfers are then accepted automatically for as long as the wallet stays unlocked; accepting is never a per-transfer action. Select **Send** to review and authorize the exact amount and recipient; that review only asks for a passphrase when the wallet is locked. If you need incoming funds to cover the send, the review asks you to authorize both accepting the funds and sending them.

A successful send or claim keeps the wallet unlocked across reloads in the same tab for up to one week. Use **Lock** before leaving a shared browser; signing out also clears the saved unlock. Using an existing unlock does not restart the timer or extend your sign-in session. If browser storage is blocked, the unlock only lasts while the page remains open.

When the network configures a recommended representative, the dashboard shows **Delegate to recommended representative** only for an open account whose current representative differs. One click prepares the change, computes work, signs locally with the unlocked wallet (prompting for its passphrase only when needed), and submits the signed block. The UI hides the action after submission to avoid blind retries; check transaction history or reload to confirm the change.

## Send links

The dashboard accepts **send links** of the form `/?to=<account ID>&amount=<WYRD>[&send_request_id=<opaque ID>]`, for example `http://localhost:8000/?to=wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3&amount=1.5&send_request_id=req_123`. The optional ID is retained through the reviewed send and included with the eventual transfer submission; it is not generated or tracked by the wallet. Existing links without the ID remain supported. When the wallet finishes loading, the recipient and amount fields are filled from the link and the link parameters are removed from the address bar so a reload never restarts the flow. If both values are valid (the recipient passes the account ID checksum and the amount is a positive WYRD value with up to 30 decimal places), the send flow starts and you must still confirm the exact amount and recipient in the review dialog, or unlock the wallet, before anything is signed; canceling sends nothing. If either value is missing or invalid, nothing is prepared: the fields keep the link's values and an error asks you to check the details and press **Send** yourself. Send links only ever prepare a transfer; they never send on their own.

## Live updates

After your wallet loads, the dashboard opens an authenticated same-origin WebSocket at `/api/ws` (the contract is documented in [backend/docs/api.md](../backend/docs/api.md)). A first `snapshot` message seeds the page, then `balance` and `pending` deltas keep the overview, the incoming list, and the pending-requests list current without a refresh. If the connection drops, the client reconnects with backoff and resynchronizes from the next `snapshot`; the page stays fully usable in the meantime, and browsers without WebSocket support simply keep the manual refresh behavior. Active send and claim flows own their own display, so live pushes are skipped while one is running.

## Local preview

1. Run `make run` from `backend/` (see the [backend setup guide](../backend/README.md)). The Go API listens privately on `127.0.0.1:8080`.
2. With NGINX installed, run these commands from the repository root:

   ```sh
   mkdir -p build/nginx
   nginx -p "$PWD/" -c deploy/nginx.conf -g 'daemon off;'
   ```

3. Open `http://localhost:8000/`.

On first sign-in, choose a separate wallet passphrase and click **Create wallet**. The browser generates and verifies the encrypted backup before saving it. Your new wallet starts empty, and later sign-ins reuse it. Keep your passphrase safe: Discord cannot recover it. To use a funded dev-only fixture instead, skip **Create wallet** and follow the [development wallet guide](../docs/DEVELOPMENT_WALLET.md).

[`deploy/nginx.conf`](../deploy/nginx.conf) is a loopback-only HTTP development config. For production, configure NGINX for the public HTTPS origin, keep the Go listener private, and use `https://<your-domain>/api/auth/callback` as the registered Discord redirect URI. Preserve the public `Host` and the OAuth state cookie path rewrite. The API limit uses the direct client IP; if deploying behind another trusted proxy, configure NGINX's real-IP handling explicitly before relying on per-client limits.

Run `node --test frontend/tests/*.test.mjs` from the repository root to run tests.

## Wallet copy

User-facing text for both pages lives in [`public/copy.mjs`](public/copy.mjs), including dialog prompts, status messages, and accessible labels. Translate the values without changing the keys or interpolation parameters. Keep the two static `<noscript>` fallbacks in the HTML in sync so they still work when JavaScript is disabled.

Both pages load [modern-normalize v3.0.1](https://github.com/sindresorhus/modern-normalize/releases/tag/v3.0.1) before `styles.css`. The stylesheet is vendored at [`public/modern-normalize.css`](public/modern-normalize.css), with its [MIT license](vendor/modern-normalize/LICENSE) kept separately.
