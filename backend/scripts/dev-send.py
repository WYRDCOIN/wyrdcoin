#!/usr/bin/env python3
"""Send raw units from the bundled development network's genesis account."""

import argparse
import http.client
import json
import os
from pathlib import Path
import re
import sys
import time


GENESIS_ACCOUNT = "nano_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo"
GENESIS_HASH = "04270D7F11C4B2B472F2854C5A59F2A7E84226CE9ED799DE75744BD7D85FC9D9"
MAX_AMOUNT = (1 << 128) - 1
HASH = re.compile(r"[0-9a-fA-F]{64}")
ACCOUNT = re.compile(r"(?:nano_|xrb_)[13][13456789abcdefghijkmnopqrstuwxyz]{59}")


class RPCRejected(ValueError):
    pass


def rpc(host, port, action, *, timeout=30, **fields):
    # Connect directly to loopback; do not use proxies, redirects or retries.
    conn = http.client.HTTPConnection(host, port, timeout=timeout)
    try:
        conn.request("POST", "/", json.dumps({"action": action, **fields}),
                     {"Content-Type": "application/json"})
        with conn.getresponse() as response:
            if response.status != 200:
                raise ValueError(f"{action}: HTTP {response.status}")
            data = json.loads(response.read(65536))
        if not isinstance(data, dict):
            raise ValueError(f"{action}: invalid RPC response")
        if "error" in data:
            # Don't print a response that could include the development key.
            detail = "" if action in ("block_create", "wallet_add") else f": {data['error']}"
            raise RPCRejected(f"{action} rejected by node{detail}")
        return data
    finally:
        conn.close()


def require_dev_node(host, port):
    version = rpc(host, port, "version")
    if version.get("network") != "dev" or version.get("network_identifier") != GENESIS_HASH:
        raise ValueError("refusing to send: RPC does not identify as the bundled dev network")


def dev_key():
    source = (Path(__file__).resolve().parents[2]
              / "node/nano-node/nano/secure/network_params.cpp")
    match = re.search(r'\bdev_private_key_data\s*=\s*"([0-9a-fA-F]{64})"', source.read_text())
    if not match:
        raise ValueError("could not find the published dev fixture key in the bundled node source")
    return match[1]


def ensure_voting_wallet(host, port, key):
    online = rpc(host, port, "representatives_online").get("representatives")
    if isinstance(online, list) and GENESIS_ACCOUNT in online:
        return

    # The node has no wallet-list RPC. Remember the script-created wallet ID
    # (never the key), and verify it before reuse in case the data dir changed.
    cache = Path(os.environ.get("XDG_CACHE_HOME") or Path.home() / ".cache")
    wallet_file = cache / "wyrdcoin" / f"dev-voter-{host.replace(':', '_')}-{port}"
    try:
        wallet = wallet_file.read_text().strip()
    except OSError:
        wallet = ""
    if HASH.fullmatch(wallet):
        try:
            exists = rpc(host, port, "wallet_contains", wallet=wallet, account=GENESIS_ACCOUNT).get("exists")
        except RPCRejected as exc:
            if str(exc) != "wallet_contains rejected by node: Wallet not found":
                raise
        else:
            if rpc(host, port, "wallet_key_valid", wallet=wallet).get("valid") != "1":
                raise ValueError("the cached dev voting wallet is locked; unlock it on the dev node first")
            if exists == "1":
                return
            if exists != "0":
                raise ValueError("node returned an invalid wallet_contains response")
            add_voter(host, port, wallet, key)
            return

    wallet = rpc(host, port, "wallet_create").get("wallet", "")
    if not HASH.fullmatch(wallet):
        raise ValueError("node did not return a voting wallet ID")
    add_voter(host, port, wallet, key)
    try:
        wallet_file.parent.mkdir(parents=True, exist_ok=True)
        wallet_file.write_text(wallet + "\n")
    except OSError:
        print("dev-send: voting wallet configured, but its ID could not be cached", file=sys.stderr)


def add_voter(host, port, wallet, key):
    result = rpc(host, port, "wallet_add", wallet=wallet, key=key, work="false")
    if result.get("account") != GENESIS_ACCOUNT:
        raise ValueError("node did not add the dev genesis voter")


def confirm(host, port, reference):
    def is_confirmed():
        return rpc(host, port, "block_info", timeout=3, hash=reference).get("confirmed") == "true"

    if is_confirmed():
        return True
    rpc(host, port, "block_confirm", timeout=3, hash=reference)
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        if is_confirmed():
            return True
        time.sleep(0.25)
    return False


def raw_amount(value):
    if not re.fullmatch(r"[0-9]+", value):
        raise ValueError("amount must be a positive whole number in raw units")
    value = value.lstrip("0")
    if not value or len(value) > 39 or int(value) > MAX_AMOUNT:
        raise ValueError("amount must be between 1 and 2^128−1 raw units")
    return int(value)


def send(host, port, target, amount):
    require_dev_node(host, port)
    # Normalize the legacy prefix so we can compare the returned destination.
    target = "nano_" + target.split("_", 1)[1]
    if rpc(host, port, "validate_account_number", account=target).get("valid") != "1":
        raise ValueError("invalid target account checksum")

    info = rpc(host, port, "account_info", account=GENESIS_ACCOUNT, representative="true")
    frontier = info.get("frontier", "")
    representative = info.get("representative", "")
    balance = info.get("balance", "")
    if (not HASH.fullmatch(frontier) or frontier == "0" * 64 or not ACCOUNT.fullmatch(representative)
            or not re.fullmatch(r"[0-9]{1,39}", balance) or int(balance) > MAX_AMOUNT):
        raise ValueError("node returned invalid genesis account state")
    if amount > int(balance):
        raise ValueError("insufficient funds in the dev genesis account")
    next_balance = str(int(balance) - amount)

    key = dev_key()
    ensure_voting_wallet(host, port, key)
    signed = rpc(host, port, "block_create", type="state", json_block="true", key=key,
                 previous=frontier, representative=representative, balance=next_balance, link=target)
    expected_hash = signed.get("hash", "")
    block = signed.get("block")
    if (not isinstance(block, dict) or not HASH.fullmatch(expected_hash)
            or block.get("account") != GENESIS_ACCOUNT or block.get("previous") != frontier
            or block.get("representative") != representative or block.get("balance") != next_balance
            or block.get("type") != "state" or block.get("link_as_account") != target):
        raise ValueError("node returned a block that does not match the requested send")

    try:
        result = rpc(host, port, "process", subtype="send", json_block="true", block=block)
        if result.get("hash") != expected_hash:
            raise ValueError("node did not return the expected hash")
    except (OSError, http.client.HTTPException, ValueError) as exc:
        raise ValueError(f"could not verify publication of {expected_hash}: {exc}. "
                         "Check that reference on the node before trying again.") from exc
    return expected_hash


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", help="recipient account ID")
    parser.add_argument("amount", help="positive whole number in raw units")
    parser.add_argument("--rpc-host", choices=("::1", "127.0.0.1"), default="::1")
    parser.add_argument("--rpc-port", type=int, default=45000,
                        help="dev node RPC port (default: %(default)s)")
    args = parser.parse_args()
    if not 1 <= args.rpc_port <= 65535:
        parser.error("RPC port must be between 1 and 65535")
    if not ACCOUNT.fullmatch(args.target):
        parser.error("invalid target account ID")
    try:
        amount = raw_amount(args.amount)
        reference = send(args.rpc_host, args.rpc_port, args.target, amount)
    except (OSError, http.client.HTTPException, ValueError, TypeError) as exc:
        print(f"dev-send: {exc}", file=sys.stderr)
        return 1

    # Always report an accepted reference, even if confirmation takes longer.
    print(reference, flush=True)
    try:
        if confirm(args.rpc_host, args.rpc_port, reference):
            return 0
    except (OSError, http.client.HTTPException, ValueError) as exc:
        print(f"dev-send: confirmation check failed: {exc}", file=sys.stderr)
    print("dev-send: send accepted but not yet confirmed; check this reference instead of resending", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
