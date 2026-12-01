# Wallet curve bundle

`../../public/vendor/wallet-curve.mjs` bundles pinned `@noble/curves` and `@noble/hashes` v2.4.0 under their MIT licenses ([curves](LICENSE), [hashes](../noble-hashes/LICENSE)). The entry file configures Noble's Edwards signing implementation for the ledger's Ed25519-BLAKE2b variant rather than standard SHA-512 Ed25519. Browser callers should use `wallet-signing.mjs`, not the low-level bundle. This JavaScript implementation does not provide native constant-time guarantees.

To reproduce the bundle from the repository root:

```sh
tmp=$(mktemp -d)
npm install --prefix "$tmp" --no-audit --no-fund --save-exact \
  @noble/curves@2.4.0 @noble/hashes@2.4.0 esbuild@0.28.2
cp frontend/vendor/noble-curves/wallet-curve.entry.mjs "$tmp/"
"$tmp/node_modules/.bin/esbuild" "$tmp/wallet-curve.entry.mjs" \
  --bundle --platform=browser --format=esm --target=es2022 --minify \
  --banner:js='/*! @noble/curves and @noble/hashes v2.4.0 (MIT), wallet curve bundle */' \
  --outfile=frontend/public/vendor/wallet-curve.mjs
rm -rf "$tmp"
```

Enrollment proof v1 signs the UTF-8 bytes of `wyrdcoin:wallet-enrollment:v1` followed by one zero byte and the 32 raw bytes of the server challenge. The proof is a detached 64-byte signature. The backend must bind each challenge to the signed-in user, check expiry, and consume it on successful enrollment. The client never signs a server-provided message directly.

`frontend/tests/wallet-signing.test.mjs` checks the adapter against the bundled node's public key, account ID, and dev genesis signature, as well as the enrollment proof's message boundaries. No wallet key or real passphrase is needed to run the tests.
