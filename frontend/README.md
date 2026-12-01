# WYRDCOIN frontend

It consists of simple html/css/js with no framework. The UI follows a brutalist approach with mostly text and minimal styling.

The wallet will show your balance, account ID, and a send form, with a link to your transaction history.

## Local preview

1. Run `make run` from `backend/` (see the [backend setup guide](../backend/README.md)). The Go API listens privately on `127.0.0.1:8080`.
2. With NGINX installed, run these commands from the repository root:

   ```sh
   mkdir -p build/nginx
   nginx -p "$PWD/" -c deploy/nginx.conf -g 'daemon off;'
   ```

3. Open `http://localhost:8000/`.

Signing in doesn't create a wallet account. To associate a funded dev-only account with a test Discord identity, follow the [development wallet guide](../docs/DEVELOPMENT_WALLET.md).

[`deploy/nginx.conf`](../deploy/nginx.conf) is a loopback-only HTTP development config. For production, configure NGINX for the public HTTPS origin, keep the Go listener private, and use `https://<your-domain>/api/auth/callback` as the registered Discord redirect URI. Preserve the public `Host` and the OAuth state cookie path rewrite. The API limit uses the direct client IP; if deploying behind another trusted proxy, configure NGINX's real-IP handling explicitly before relying on per-client limits.

Run `node --test frontend/tests/*.test.mjs` from the repository root to test the API client, encrypted wallet key format, and enrollment proof adapter without NGINX or a backend. Key generation, encryption, and enrollment proofs are not yet wired into account setup or sign-in.

Both pages load [modern-normalize v3.0.1](https://github.com/sindresorhus/modern-normalize/releases/tag/v3.0.1) before `styles.css`. The stylesheet is vendored at [`public/modern-normalize.css`](public/modern-normalize.css), with its [MIT license](vendor/modern-normalize/LICENSE) kept separately.
