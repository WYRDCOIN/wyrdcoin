#!/usr/bin/env python3
"""Send raw units from the bundled development network's genesis account."""

import argparse
import http.client
import json
import re
import sys
from pathlib import Path


MAX_AMOUNT = (1 << 128) - 1
HASH = re.compile(r"[0-9a-fA-F]{64}")
ACCOUNT = re.compile(r"wyrd_[13][13456789abcdefghijkmnopqrstuwxyz]{59}")
GENESIS_ACCOUNT = "wyrd_37hcsbx8iqnx7gwyt4so7soa1y93uqwc6rcrjmfy9wnggijxsnjxzqp8iz81"



def rpc(host, port, action, *, timeout=30, **fields):
    # Connect directly to loopback; do not use proxies, redirects or retries.
    conn = http.client.HTTPConnection(host, port, timeout=timeout)
    try:
        try:
            conn.request("POST", "/", json.dumps({"action": action, **fields}),
                         {"Content-Type": "application/json"})
            with conn.getresponse() as response:
                if response.status != 200:
                    raise ValueError(f"{action}: HTTP {response.status}")
                data = json.loads(response.read(65536))
        except (OSError, http.client.HTTPException, json.JSONDecodeError) as error:
            raise ValueError(f"{action}: {error}") from error
        if not isinstance(data, dict):
            raise TypeError(f"{action}: invalid RPC response")
        if "error" in data:
            raise ValueError(f"{action} rejected by node: {data['error']}")
        return data
    finally:
        conn.close()


def require_dev_node(host, port):
    network = rpc(host, port, "version").get("network")
    if network != "dev":
        raise ValueError(f"refusing to send: expected local dev network, RPC reports {network!r}")


def dev_key():
    return "970C859B3BD7F4C702923C2C42BF145E0D041EDEEDA3C30DD03F472ED9AB9C0C"


def raw_amount(value):
    if not re.fullmatch(r"[0-9]+", value):
        raise ValueError("amount must be a positive whole number in raw units")
    value = value.lstrip("0")
    if not value or len(value) > 39 or int(value) > MAX_AMOUNT:
        raise ValueError("amount must be between 1 and 2^128−1 raw units")
    return int(value)


def send(host, port, target, amount):
    require_dev_node(host, port)
    if rpc(host, port, "validate_account_number", account=target).get("valid") != "1":
        raise ValueError("invalid target account checksum")

    key = dev_key()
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

    signed = rpc(host, port, "block_create", type="state", json_block="true", key=key,
                 previous=frontier, representative=representative, balance=next_balance, link=target)
    expected_hash = signed.get("hash", "")
    block = signed.get("block")
    if not isinstance(block, dict):
        raise ValueError("node returned no JSON block")
    expected_link = rpc(host, port, "account_key", account=target).get("key", "")
    mismatches = {
        field: (block.get(field), expected)
        for field, expected in {
            "account": GENESIS_ACCOUNT,
            "previous": frontier,
            "representative": representative,
            "balance": next_balance,
            "type": "state",
            "link": expected_link,
            "link_as_account": target,
        }.items()
        if block.get(field) != expected
    }
    if not HASH.fullmatch(expected_hash) or mismatches:
        raise ValueError(f"node returned an unexpected block (field: actual, expected): {mismatches}")

    result = rpc(host, port, "process", subtype="send", json_block="true", block=block)
    if result.get("hash") != expected_hash:
        raise ValueError("node did not return the expected hash")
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

    print(reference)
    return 0


if __name__ == "__main__":
    sys.exit(main())
