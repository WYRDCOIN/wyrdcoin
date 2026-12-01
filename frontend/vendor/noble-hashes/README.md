# Argon2id bundle

`../../public/vendor/argon2.mjs` contains the browser-compatible `argon2idAsync` export from [@noble/hashes 2.4.0](https://github.com/paulmillr/noble-hashes/tree/2.4.0). Its [MIT license](LICENSE) is included here. No package install or bundler is needed to run the wallet.

To reproduce the bundle from the repository root with Node.js and npm:

```sh
tmp=$(mktemp -d)
npm install --prefix "$tmp" --no-audit --no-fund --save-exact @noble/hashes@2.4.0 esbuild@0.28.2
printf '%s\n' "export {argon2idAsync} from '@noble/hashes/argon2.js';" > "$tmp/argon2.mjs"
"$tmp/node_modules/.bin/esbuild" "$tmp/argon2.mjs" --bundle --platform=browser --format=esm \
  --target=es2022 --minify --banner:js='/*! @noble/hashes v2.4.0 (MIT), Argon2id bundle */' \
  --outfile=frontend/public/vendor/argon2.mjs
rm -rf "$tmp"
```

`frontend/tests/wallet-key.test.mjs` verifies the envelope against an independent Argon2id and AES-GCM fixture. This bundle only derives encryption keys; it does not implement wallet signing.
