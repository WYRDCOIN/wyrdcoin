# WYRDCOIN Node Local Setup Guide

Build the bundled node, not an upstream Nano binary. Use only `--network dev` with a fresh data directory; see [network fork status](NETWORK_FORK.md). For the wallet backend's dev setup, follow [backend/README.md](../backend/README.md).

## Prerequisites

- Nano node binary built and available
- Access to terminal/shell
- Bash shell (for running scripts)

## Quick Start Commands

### 1. Initialize the Node

Initialize a node with a specific network and data directory:

```bash
# Create a data directory
mkdir -p ~/nano_data/dev

# Initialize the node (dev network for testing)
nano_node --initialize --data_path ~/nano_data/dev --network dev
```

`dev` and `beta` are the supported daemon networks; `live` and `test` are blocked until production genesis and signers are configured. For the beta network, see the [network fork status](NETWORK_FORK.md) — note that beta requires `--enable_voting` and RPC port 55000.

### 2. Start the RPC Daemon

Run the RPC daemon to enable transaction operations:

```bash
nano_rpc --daemon --data_path ~/nano_data/dev --network dev
```

The RPC daemon runs in the background. To check if it's running:
```bash
ps aux | grep nano_rpc
```

### 3. Create a Wallet

Create a wallet with a seed phrase:

```bash
# Generate a random seed (or use your own)
SEED="YOUR_SEED_HERE"

# Create wallet
wallet_id=$(nano_node --wallet_create --data_path ~/nano_data/dev --seed $SEED)

echo "Wallet ID: $wallet_id"
```

### 4. Verify Wallet Creation

Decrypt and verify the wallet:

```bash
# Decrypt wallet (shows seed for verification)
nano_node --wallet_decrypt_unsafe --wallet $wallet_id --data_path ~/nano_data/dev

# List wallet contents
nano_node --wallet_list --data_path ~/nano_data/dev
```

### 5. Make a Transaction

Send a transaction using the RPC:

```bash
# Send 1000000000000000000000000000000 WRD to another account
# Format: POST /nano/send with JSON body:
# {
#   "action": "send",
#   "wallet": "<wallet_id>",
#   "source": "<source_account>",
#   "destination": "<destination_account>",
#   "amount": "1000000000000000000000000000000"
# }
```

**CURL Example:**
```bash
# First, get a work hash for the transaction
WORK_HASH=$(nano_node --work_generate --account <source_account> --network dev)

# Send the transaction
curl -X POST \
  -H "Content-Type: application/json" \
  -d '{
    "action": "send",
    "wallet": "<wallet_id>",
    "source": "<source_account>",
    "destination": "<destination_account>",
    "amount": "1000000000000000000000000000000",
    "work": "<WORK_HASH>"
  }' \
  http://localhost:8080/nano
```

## Complete Setup Script

Here's a complete script to set up everything in one go:

```bash
#!/bin/bash
set -eu

# Configuration
DATA_PATH=~/nano_data/dev
NETWORK="dev"
SEED="CEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEEDCEED"

# Step 1: Initialize
echo "Initializing node..."
nano_node --initialize --data_path $DATA_PATH --network $NETWORK

# Step 2: Create wallet
echo "Creating wallet..."
wallet_id=$(nano_node --wallet_create --data_path $DATA_PATH --seed $SEED)
echo "Wallet ID: $wallet_id"

# Step 3: Verify wallet
echo "Verifying wallet..."
nano_node --wallet_list --data_path $DATA_PATH

# Step 4: Start RPC daemon (background)
echo "Starting RPC daemon..."
nano_rpc --daemon --data_path $DATA_PATH --network $NETWORK &
RPC_PID=$!
echo "RPC daemon PID: $RPC_PID"

# Wait for RPC to be ready
echo "Waiting for RPC to be ready..."
sleep 5

echo "Setup complete! Node is running with:"
echo "  - Data path: $DATA_PATH"
echo "  - Network: $NETWORK"
echo "  - Wallet ID: $wallet_id"
echo "  - RPC daemon PID: $RPC_PID"
```

## Useful Commands

### Check Block Count
```bash
nano_node --debug_block_count --data_path ~/nano_data/dev --network dev
```

### Dump Block Information
```bash
nano_node --debug_block_dump --data_path ~/nano_data/dev --network dev
```

### Generate Work for Transaction
```bash
nano_node --work_generate --account <account_id> --network dev
```

### List All Wallet Accounts
```bash
nano_node --wallet_list --data_path ~/nano_data/dev
```

### Decrypt Wallet (unsafe - shows private seed)
```bash
nano_node --wallet_decrypt_unsafe --wallet <wallet_id> --data_path ~/nano_data/dev
```

## Data Directory Structure

The data directory contains:
- `log/` - Log files
- `wallets/` - Wallet storage
- `ledger` - Ledger database
- `config` - Configuration files

## Stopping the RPC Daemon

To stop the RPC daemon:

```bash
# Find the process
ps aux | grep nano_rpc

# Kill it
kill <RPC_PID>

# Or use signal
kill -INT <RPC_PID>
```

## Common Issues

### Port Already in Use
If port 8080 is already in use:
1. Kill the existing process: `kill <existing_pid>`
2. Or use a different port (requires modifying configuration)

### Network Not Starting
Check the logs:
```bash
ls -la ~/nano_data/dev/log/
tail -f ~/nano_data/dev/log/log_*.log
```

### Wallet Creation Fails
Make sure you have a valid seed. The node will generate a random seed if not provided.

## Testing Transactions

Here's a test script to make transactions:

```bash
#!/bin/bash
set -eu

DATA_PATH=~/nano_data/dev
NETWORK="dev"
RPC_URL="http://localhost:8080/nano"

# Get source and destination accounts
SOURCE_ACCOUNT="1"
DEST_ACCOUNT="2"

# Get work for transaction
echo "Generating work..."
WORK=$(nano_node --work_generate --account $SOURCE_ACCOUNT --network $NETWORK)

# Send transaction
echo "Sending transaction..."
curl -X POST \
  -H "Content-Type: application/json" \
  -d "{
    \"action\": \"send\",
    \"wallet\": \"$wallet_id\",
    \"source\": \"$SOURCE_ACCOUNT\",
    \"destination\": \"$DEST_ACCOUNT\",
    \"amount\": \"1000000000000000000000000000000\",
    \"work\": \"$WORK\"
  }" \
  $RPC_URL

echo "Transaction sent!"
```

## Next Steps

- Add more wallets using `--wallet_create`
- Create accounts using `--key_create`
- Expand wallet addresses using `--key_expand`
- Monitor transaction history via RPC
- Set up node persistence and backups
