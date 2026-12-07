#!/usr/bin/env python3
"""Generate genesis data for Wyrdcoin using the node CLI.

Usage:
  generate_genesis.py [command] [options]

Commands:
  generate          Generate genesis for a selected network (default: dev)
  generate-keypair  Reuse or create a network-specific keypair
  help              Show this help

Options (for `generate`):
  --network, -n NAME     Network type: dev, test, beta, or live (default: dev)
  --supply, -s NANO      Initial supply in nano (default: 1000000000)
  --account ADDRESS      Account address to use for the genesis block
  --private-key HEX      Private key (hex) matching --account
  --yes, -y              Accept all defaults / reuse existing keypairs,
                         never prompting

If --account is not given, the script reuses or creates the network-specific
keypair file (genesis_<network>_keypair.json). All arguments are optional;
when a value is missing the script falls back to interactive prompts.

Examples:
  generate_genesis.py generate
  generate_genesis.py generate --network dev --supply 1000000000 --yes
  generate_genesis.py generate-keypair --network test --yes
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
from pathlib import Path


PROJECT_ROOT = Path(__file__).resolve().parent
NANO_NODE_DIR = PROJECT_ROOT / "node" / "nano-node"
NETWORK_PARAMS_CPP = NANO_NODE_DIR / "nano" / "secure" / "network_params.cpp"
NETWORK_TYPES = {
    "dev": ("nano_dev_account", "nano_dev_network"),
    "test": ("nano_test_account", "nano_test_network"),
    "beta": ("nano_beta_account", "nano_beta_network"),
    "live": ("nano_live_account", "nano_live_network"),
}


def run_command(cmd: list[str], cwd: Path | None = None) -> tuple[int, str, str]:
    """Run a command and return its status, stdout, and stderr."""
    print(f"Running command: {' '.join(cmd)}")
    try:
        result = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=False)
        return result.returncode, result.stdout, result.stderr
    except FileNotFoundError:
        return -1, "", f"Command not found: {cmd[0]}"


def nano_node_binary(node_dir: Path | None = None) -> Path:
    """Resolve the node executable from either a build root or executable path."""
    node_dir = node_dir or NANO_NODE_DIR
    return node_dir / "nano_node" if node_dir.name == "nano-node" else node_dir


def check_binary_exists(binary: str, cwd: Path) -> bool:
    """Check if a requested executable exists and is executable."""
    paths = [cwd / binary]
    if binary == "nano_node":
        paths.insert(0, cwd / "nano_node" / binary)
    return any(path.is_file() and path.stat().st_mode & 0o111 for path in paths)


def generate_genesis_keypair(nano_node: Path) -> dict:
    """Generate a keypair using the node CLI."""
    print("Generating new keypair...")
    code, stdout, stderr = run_command([str(nano_node_binary(nano_node)), "--key_create", "1"])
    if code:
        print(f"Failed to generate keypair: {stderr}")
        return {}

    labels = {"Private:": "private_key", "Public:": "public_key", "Account:": "account"}
    keypair = {}
    for line in str(stdout).splitlines():
        label = next((label for label in labels if line.strip().startswith(label)), None)
        if label:
            keypair[labels[label]] = line.strip()[len(label):].strip()

    if not all(field in keypair for field in labels.values()):
        print("Failed to parse keypair output")
        print(f"Stdout: {stdout}\nStderr: {stderr}")
        return {}
    return keypair


def generate_genesis_block(nano_node: Path, private_key: str, account: str, supply: int) -> dict:
    """Generate a genesis block using debug_bootstrap_generate and its private key."""
    print(f"\nGenerating genesis block...\n   Supply: {supply} nano\n   Account: {account}")
    code, stdout, stderr = run_command(
        [
            str(nano_node_binary(nano_node)),
            "--debug_bootstrap_generate",
            "--key",
            private_key,
        ]
    )
    if code:
        print(f"Failed to generate genesis block (exit code {code}): {stderr.strip() or stdout.strip()}")
        return {}

    blocks = []
    # This CLI prints descriptive key lines before concatenated block JSON objects.
    decoder = json.JSONDecoder()
    for offset, character in enumerate(stdout):
        if character != "{":
            continue
        try:
            block, _ = decoder.raw_decode(stdout[offset:])
        except json.JSONDecodeError:
            continue
        if isinstance(block, dict) and "type" in block and "source" in block:
            blocks.append(block)

    if not blocks:
        print("No genesis blocks found in node output.")
        if stdout.strip():
            print(f"Node stdout:\n{stdout.strip()}")
        if stderr.strip():
            print(f"Node stderr:\n{stderr.strip()}")
        return {}

    return {"genesis_block": blocks[0], "supply_nano": supply - 1, "all_blocks": blocks}


def get_network_type_map(network: str) -> tuple[str, str]:
    """Map a network name to its C++ account and network constants."""
    return NETWORK_TYPES.get(network, (f"nano_{network}_account", f"nano_{network}_network"))


def modify_source_code(genesis_data: str, account: str, network: str, output_file: Path) -> bool:
    """Update existing network parameters for a generated genesis block.

    Only networks whose ledger constants are already represented in this fork are
    supported. Fail before writing if the source layout or network key support is
    incompatible, rather than generating C++ that cannot compile.
    """
    genesis = json.loads(genesis_data)
    if network not in NETWORK_TYPES:
        raise ValueError(f"Unsupported network: {network}")
    if not isinstance(genesis, dict) or not all(
        isinstance(genesis.get(field), str) and genesis[field]
        for field in ("source", "account")
    ):
        raise ValueError("Genesis JSON must contain non-empty string source and account fields")
    if not output_file.exists():
        raise FileNotFoundError(output_file)

    if output_file.resolve() != NETWORK_PARAMS_CPP.resolve():
        raise ValueError(f"Refusing to modify an unexpected source file: {output_file}")

    content = output_file.read_text()
    network_name = network.lower()
    genesis_marker = f"{network_name}_genesis_data"
    genesis_start = content.find(genesis_marker)
    if genesis_start < 0:
        raise ValueError(f"Could not find the existing {network} genesis declaration")

    if network == "test":
        # Preserve the test network's environment override and replace its fallback.
        test_prefix = 'std::string const test_genesis_data = nano::env::get ("NANO_TEST_GENESIS_BLOCK").value_or ('
        declaration_start = content.find(test_prefix)
        if declaration_start < 0:
            raise ValueError("Could not find the test genesis environment override")
        raw_start = content.find('R"%%%(', declaration_start + len(test_prefix))
        raw_end = content.find(')%%%"', raw_start)
        if raw_start < 0 or raw_end < 0:
            raise ValueError("Could not locate the test genesis fallback initializer")
        content = (
            content[:raw_start]
            + f'R"%%%({json.dumps(genesis, indent=2)})%%%"'
            + content[raw_end + len(')%%%"'):]
        )
    else:
        # Replace only the raw-string initializer to preserve surrounding syntax.
        raw_start = content.find('R"%%%(', genesis_start)
        raw_end = content.find(')%%%"', raw_start)
        if raw_start < 0 or raw_end < 0:
            raise ValueError(f"Could not locate the {network} genesis initializer")
        content = (
            content[:raw_start]
            + f'R"%%%({json.dumps(genesis, indent=2)})%%%"'
            + content[raw_end + len(')%%%"'):]
        )

    # Keep the account comment beside the public key declaration, as in the
    # existing network parameter definitions.
    key_comment_pattern = f"// {account}"
    if network == "test":
        key_declaration = "std::string const test_public_key_data"
    else:
        key_declaration = f"char const * {network_name}_public_key_data"
    key_line_start = content.rfind("\n", 0, content.find(key_declaration)) + 1
    key_line_end = content.find("\n", key_line_start)
    if key_line_start < 0 or key_line_end < 0:
        raise ValueError(f"Could not locate the {network} public key declaration line")
    key_line = content[key_line_start:key_line_end]
    key_line = key_line.split("//", 1)[0].rstrip()
    content = content[:key_line_start] + key_line + f" {key_comment_pattern}" + content[key_line_end:]

    if network == "dev":
        # The dev genesis keypair is used by tests and dev signing; keep both keys in sync.
        for declaration, value in (
            ("dev_private_key_data", genesis["source"]),
            ("dev_public_key_data", genesis["source"]),
        ):
            key_declaration = f"char const * {declaration} ="
            key_start = content.find(key_declaration)
            if key_start < 0:
                raise ValueError(f"Could not find the {declaration} declaration")
            value_start = key_start + len(key_declaration)
            key_end = content.find(";", value_start)
            if key_end < 0:
                raise ValueError(f"Could not locate the {declaration} initializer")
            content = content[:value_start] + f' "{value}"' + content[key_end:]
    elif network == "test":
        # Keep the runtime override while updating the fallback to the new key.
        key_declaration = 'std::string const test_public_key_data = nano::env::get ("NANO_TEST_GENESIS_PUB").value_or ('
        key_start = content.find(key_declaration)
        if key_start < 0:
            raise ValueError("Could not find the test public key environment override")
        raw_start = content.find('"', key_start + len(key_declaration))
        raw_end = content.find('"', raw_start + 1)
        if raw_start < 0 or raw_end < 0:
            raise ValueError("Could not locate the test public key fallback")
        content = content[:raw_start] + f'"{genesis["source"]}"' + content[raw_end + 1 :]
    else:
        # Beta/live account data is represented by one existing C string each.
        key_declaration = f"char const * {network_name}_public_key_data ="
        key_start = content.find(key_declaration)
        if key_start < 0:
            raise ValueError(f"Could not find the {network} public key declaration")
        value_start = key_start + len(key_declaration)
        key_end = content.find(";", value_start)
        if key_end < 0:
            raise ValueError(f"Could not locate the {network} public key initializer")
        content = content[:value_start] + f' "{genesis["source"]}"' + content[key_end:]

    # Validate the account before any disk write. The address encoding isn't
    # derivable from the public key text alone, so require it to match the block.
    if genesis["account"] != account:
        raise ValueError("Genesis block account does not match the requested account")

    output_file.write_text(content)
    print(f"Updated {network} genesis data and key in {output_file}")
    return True


def get_user_input(prompt: str, default: str | None = None, non_interactive: bool = False) -> str:
    """Read input, applying the default when the response is empty.

    In non-interactive mode the prompt is skipped entirely and the default
    (or an empty string) is returned.
    """
    if non_interactive:
        return default or ""
    response = input(f"{prompt} [{default}]: " if default is not None else f"{prompt}: ").strip()
    return response or default or ""


def keypair_path(network: str) -> Path:
    """Return the network-specific keypair file path."""
    return PROJECT_ROOT / f"genesis_{network}_keypair.json"


def load_keypair(path: Path) -> dict:
    """Load and validate a saved keypair file."""
    try:
        keypair = json.loads(path.read_text())
    except (OSError, json.JSONDecodeError) as error:
        print(f"Could not read keypair file {path}: {error}")
        return {}
    required_fields = ("private_key", "public_key", "account")
    if not isinstance(keypair, dict) or not all(keypair.get(field) for field in required_fields):
        print(f"Keypair file is missing required fields: {path}")
        return {}
    return keypair


def save_json(path: Path, data: dict) -> bool:
    """Save data without replacing an existing sensitive keypair file."""
    try:
        with path.open("x") as output_file:
            output_file.write(json.dumps(data, indent=2) + "\n")
    except FileExistsError:
        print(f"Refusing to overwrite existing keypair file: {path}")
        return False
    path.chmod(0o600)
    return True


def get_or_create_keypair(network: str, non_interactive: bool = False) -> dict:
    """Offer to reuse or create a network-specific keypair."""
    path = keypair_path(network)
    if path.exists():
        choice = get_user_input(
            f"Keypair file for {network} already exists at {path}. Reuse it? (Y/n)",
            "Y" if non_interactive else None,
            non_interactive=non_interactive,
        ).lower()
        if choice in {"", "y", "yes"}:
            keypair = load_keypair(path)
            if keypair:
                return keypair
            print("The saved keypair is invalid; cannot safely reuse it.")
            return {}
        if choice not in {"n", "no"}:
            print("Please answer yes or no.")
            return {}
        print("A new keypair would overwrite the existing file. Aborting without changes.")
        return {}

    keypair = generate_genesis_keypair(NANO_NODE_DIR)
    if not keypair:
        return {}
    if not save_json(path, keypair):
        print("Could not safely save the new keypair; it will not be used.")
        return {}
    print(f"Keypair saved to: {path}. Keep it secure!")
    return keypair


def print_rebuild_instructions() -> None:
    print(f"\nRemember to recompile after modifications:\n   cd {NANO_NODE_DIR}\n   rm -rf CMakeCache.txt CMakeFiles\n   cmake .\n   make -j$(nproc)")


def parse_args(argv: list[str]) -> argparse.Namespace:
    """Parse command-line arguments, falling back to interactive prompts."""
    parser = argparse.ArgumentParser(
        prog="generate_genesis.py",
        description=__doc__,
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    parser.add_argument("command", nargs="?", default="help", help="generate, generate-keypair, or help")
    parser.add_argument("--network", "-n", default=None, help="Network type: dev, test, beta, or live")
    parser.add_argument("--supply", "-s", type=int, default=None, help="Initial supply in nano")
    parser.add_argument("--account", default=None, help="Account address for the genesis block")
    parser.add_argument("--private-key", default=None, help="Private key (hex) matching --account")
    parser.add_argument(
        "--yes", "-y", action="store_true", help="Accept defaults / reuse existing keypairs without prompting"
    )
    return parser.parse_args(argv[1:])


def main() -> int:
    """Run the requested genesis-generation command."""
    args = parse_args(sys.argv)
    command = args.command.lower()
    if command == "prod":
        command = "generate"
    if command in {"help", "-h"}:
        parser = argparse.ArgumentParser(prog="generate_genesis.py", description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
        parser.print_help()
        return 0
    if command not in {"generate", "generate-keypair"}:
        print(f"Unknown command: {command}\nUse 'help' for available commands")
        return 1
    non_interactive = args.yes
    if not check_binary_exists("nano_node", NANO_NODE_DIR):
        print(f"nano_node binary not found at {nano_node_binary()}\nPlease build the node first.")
        return 1

    if command == "generate-keypair":
        network = (
            args.network or get_user_input("Network type (dev/test/beta/live)", "dev", non_interactive)
        ).lower()
        if network not in NETWORK_TYPES:
            print("Invalid network type. Use: dev, test, beta, or live")
            return 1
        if not get_or_create_keypair(network, non_interactive):
            return 1
        return 0

    supply = 1_000_000_000
    network = (
        args.network or get_user_input("Network type (dev/test/beta/live)", "dev", non_interactive)
    ).lower()
    if network not in NETWORK_TYPES:
        print("Invalid network type. Use: dev, test, beta, or live")
        return 1
    try:
        supply = args.supply if args.supply is not None else int(
            get_user_input("Initial supply in nano", str(supply), non_interactive)
        )
        if supply <= 0:
            raise ValueError
    except ValueError:
        print("Invalid supply amount. Please enter a positive whole number.")
        return 1

    account = args.account or get_user_input(
        "Account address (leave empty to reuse or create a keypair)", None, non_interactive
    )
    if account:
        private_key = args.private_key or get_user_input("Private key (hex)", None, non_interactive)
        if not private_key:
            print("Private key is required for existing accounts")
            return 1
        keypair = {}
    else:
        keypair = get_or_create_keypair(network, non_interactive)
        if not keypair:
            return 1
        account = keypair["account"]
        private_key = keypair["private_key"]

    result = generate_genesis_block(NANO_NODE_DIR, private_key, account, supply)
    if not result:
        return 1
    if result["genesis_block"].get("account") != account:
        print(
            "Generated genesis account does not match the selected account. "
            "Source code was not modified. Check that the keypair matches the account."
        )
        return 1

    print("\nGenesis block generated:\n" + json.dumps(result["genesis_block"], indent=2))
    modify_source_code(json.dumps(result["genesis_block"], indent=2), account, network, NETWORK_PARAMS_CPP)
    print(f"\nModified file: {NETWORK_PARAMS_CPP}")
    print_rebuild_instructions()
    print(f"\nTest the genesis with: ./nano_node --network {network} --data_path /tmp/{network}_test --initialize")
    return 0


if __name__ == "__main__":
    sys.exit(main())
