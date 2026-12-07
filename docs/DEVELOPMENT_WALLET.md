# Set up a development wallet

This is a local test fixture, not a production onboarding or recovery procedure. Use a test Discord identity and a fresh database. Discord sign-in creates a user and a session. The browser normally prompts the user to create a new, unfunded account afterward. Skip that prompt if you want to attach the funded fixture below. Until an account is assigned, `GET /api/wallet` returns an error even though `GET /api/auth/me` succeeds.

## Start an isolated dev instance

Build the bundled node as described in the [backend setup guide](../backend/README.md). Install `sqlite3`, `curl`, and `jq`. If `backend/.env` does not exist, copy [`backend/.env.example`](../backend/.env.example) to it. Fill in `DISCORD_CLIENT_ID` and `DISCORD_CLIENT_SECRET` for your test Discord application in that file. Set `DISCORD_REDIRECT_URI=http://localhost:8000/api/auth/callback` and register that exact URL in the Discord Developer Portal. Stop any other backend on port 8080 before starting this instance. You can reuse the local NGINX instance.

From the repository root, run:

```sh
dev_dir=$(mktemp -d)
printf 'Dev data directory: %s\n' "$dev_dir"
node/nano-node/nano_node --daemon --network dev --data_path "$dev_dir/node" \
  --config rpc.enable=true --config node.peering_port=0 \
  --config node.enable_upnp=false --rpcconfig 'address="::1"' --rpcconfig port=45001 \
  --rpcconfig enable_control=true \
  --disable_reachout --disable_reachout_preconfigured \
  --disable_tcp_realtime --disable_bootstrap_listener >"$dev_dir/node.log" 2>&1 &
node_pid=$!
```

RPC control is enabled for the fixture script below. Keep this RPC listener on loopback and use it only on the isolated dev node.

Wait for the local RPC to report the bundled development network. If this check fails, don't assign or use the fixture account; check the node log and port first.

```sh
curl --noproxy '*' -fsS -H 'Content-Type: application/json' \
  --data '{"action":"version"}' 'http://[::1]:45001' |
  jq -e '.network == "dev" and .network_identifier == "04270D7F11C4B2B472F2854C5A59F2A7E84226CE9ED799DE75744BD7D85FC9D9"'
```

In the same shell, start the backend with overrides for this run only:

```sh
(cd backend && DATABASE_DSN="$dev_dir/wallet.db" NANO_RPC_URL='http://[::1]:45001' make run)
```

With [NGINX running](../frontend/README.md#local-preview), open `http://localhost:8000/` and sign in with Discord. **Do not click Create wallet.** Visit `http://localhost:8000/api/auth/me` in the same browser and copy `user.discord_id` (the numeric ID, not the username). Keep the browser session open.

## Associate the test user with the funded account

The bundled dev network starts with the account below funded at genesis. It has a publicly known test key. Never fund or use this account on a real network.

In a second shell, set `dev_dir` to the path printed above and `discord_id` to the copied ID. Then run:

```sh
dev_dir=/tmp/REPLACE_WITH_PRINTED_DIRECTORY
discord_id=REPLACE_WITH_TEST_DISCORD_ID
account=wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa

case "$discord_id" in
  ''|*[!0-9]*) printf 'Use the numeric ID from /api/auth/me.\n' >&2 ;;
  *) sqlite3 -bail "$dev_dir/wallet.db" <<SQL
UPDATE users SET nano_account = '$account'
WHERE discord_id = '$discord_id' AND nano_account = '';
SELECT changes() AS updated_rows;
SELECT nano_account FROM users WHERE discord_id = '$discord_id';
SQL
  ;;
esac
```

On the first run, expect `1` followed by the public account ID. If you get `0` with no account, check that you used the database for this run and signed in first. If an account is already assigned, the command leaves it untouched.

Open `http://localhost:8000/api/wallet` in the same browser. On fresh dev data, the first entry in `accounts` should have the public ID above and a `balance` of `"340282366920938463463374607431768211455"` (a decimal string in raw units). You do not need a signing key for this read.

## Verify first and subsequent claims

Use a separate test Discord identity with no assigned account on this same isolated dev instance. This time, choose **Create wallet** and save the test passphrase. Copy the new Account ID and use the dev send script below to send it `40`. Reload the dashboard after the send confirms. **Total funds** and **Incoming** should show `40`, and **Available to spend** should show `0`.

Select **Show incoming transfers**, then **Review claim** on the transfer. Check the source and amount, enter the wallet passphrase, and choose **Confirm and claim**. The acceptance message gives a reference. Once the claim is confirmed, reload if necessary: spendable should be `40`, incoming should be `0`, and history should show the claim. Send another `17` with the same script and repeat; spendable should now be `57` and history should show both claims.

To test claiming with one unlock, enable **Automatically accept while the wallet is unlocked** and send two more transfers. Review and confirm either transfer with your passphrase. Both transfers should be accepted. Reload the same tab, confirm the wallet is still unlocked, and send one more transfer; it should be accepted automatically. Select **Lock** or disable automatic claiming, then reload and verify that new transfers stay under **Incoming transfers**. Unless ended earlier, the unlock expires one week after you entered the passphrase; reloading does not reset that timer.

## Send test funds from the dev genesis account

With the isolated node running, pass a recipient account ID and an amount in raw units to the fixture script. It uses Python 3's standard library and defaults to the bundled dev node's loopback RPC at `[::1]:45000`. This guide starts a separate node on `45001`, so pass that port explicitly:

```sh
python3 backend/scripts/dev-send.py --rpc-port 45001 "$target_account" 40
```

The script verifies the dev network before using the published fixture key. If the dev genesis representative isn't online, it reuses or creates a local voting wallet and imports the fixture key as needed. It caches only the wallet ID under `$XDG_CACHE_HOME/wyrdcoin` (default `~/.cache/wyrdcoin`), not the key. It prints the accepted transaction reference and waits briefly for confirmation. If it warns that the send is still unconfirmed, check that reference instead of sending again. Once confirmed, the send appears under **Incoming** on the recipient's dashboard.

## Make the matching test key available locally

From the repository root, extract the **published dev fixture only** from the bundled source into your private temporary directory. Extraction alone doesn't import it into the node or send it to the backend. Keep the file local. The send script does not require this extraction step.

```sh
(umask 077
 sed -n 's/.*dev_private_key_data = "\([[:xdigit:]]\{64\}\)";.*/\1/p' \
   node/nano-node/nano/secure/network_params.cpp > "$dev_dir/signing-key"
 grep -Eq '^[[:xdigit:]]{64}$' "$dev_dir/signing-key")
```

If the last command fails, don't use the file. Never put signing keys in `.env`, API requests, browser storage, or commits. Keep Discord credentials in the Git-ignored `backend/.env`. When done, stop the backend and the dev node (`kill "$node_pid"` from the first shell), then delete the temporary directory. The genesis fixture does not exercise self-service provisioning or key recovery.
