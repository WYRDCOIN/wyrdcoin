# WYRDCOIN frontend

It consists of simple html/css/js with no framework. The UI follows a brutalist approach with mostly text and minimal styling.

The dashboard shows your exact balance and public account ID, and links to transaction history.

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

For accounts with an encrypted backup, **Confirm and sign locally** unlocks the wallet for one reviewed transfer. If the prepared transfer no longer matches the displayed balance, reload the wallet before trying again. After signing, the wallet generates the required transfer work on this device. You can cancel while it runs, and it stops when the review expires. Generation can time out on slower devices or networks with higher work thresholds. The browser does not submit the transfer or move funds yet. Wallet setup and local signing require a secure browser context (HTTPS or localhost).

Run `node --test frontend/tests/*.test.mjs` from the repository root to test the API client, history pagination, transfer review, local signing and work generation, encrypted wallet key format, and enrollment proofs without NGINX or a backend.

Both pages load [modern-normalize v3.0.1](https://github.com/sindresorhus/modern-normalize/releases/tag/v3.0.1) before `styles.css`. The stylesheet is vendored at [`public/modern-normalize.css`](public/modern-normalize.css), with its [MIT license](vendor/modern-normalize/LICENSE) kept separately.
