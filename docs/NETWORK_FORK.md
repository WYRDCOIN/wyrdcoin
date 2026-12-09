# WYRDCOIN network fork

The fork currently supports **local development only**. Use the bundled node source with `--network dev`, a fresh node data directory, and a separate development wallet database. Do not expose dev RPC or peering to the Internet. The dev genesis and voting key are public fixtures; they must never secure real balances. The node CLI refuses to start non-dev daemons until independent genesis and epoch signers are configured.

| Profile | P2P header ID | Status |
| --- | --- | --- |
| `dev` | `WD` (`0x5744`) | Local testing |
| `beta` | `WB` (`0x5742`) | Active — minimal network, single genesis account |
| `live` | `WL` (`0x574C`) | Reserved |
| `test` | `WT` (`0x5754`) | Reserved |

## Running the beta network

Beta has an independent genesis and epoch signer (the genesis account itself, `wyrd_377dnsahyabt9k1jqc4pkdm5w6yy4fhx833qdhnaxhx1y6t7k98afuymtsd9`); its private key lives only in `genesis_beta_keypair.json` (mode 600, never committed). The node CLI allows `--daemon` on `dev` and `beta` only (`nano/nano_node/entry.cpp`).

Beta uses full (non-dev) PoW and the beta work thresholds, and its default ports are P2P 54000, RPC 55000, WS 57000.

```bash
# 1. Generate the genesis (once; patches network_params.cpp and rebuilds)
go run ./scripts/cmd/generate-genesis generate --network beta --yes

# 2. Initialize a fresh data directory (never reuse the dev one)
./node/nano-node/nano_node --network beta --data_path ./nano_data/beta --initialize

# 3. Run the daemon; --enable_voting is REQUIRED — without it the node
#    never casts representative votes and no transaction confirms
./node/nano-node/nano_node --daemon --network beta --data_path ./nano_data/beta \
  --enable_rpc --rpcconfig enable_control=true --enable_voting

# 4. Load the genesis key so the node can vote and confirm (once per data dir)
go run ./scripts/cmd/generate-genesis load-key --network beta --rpc-url http://[::1]:55000
```

Verify with `curl -s -d '{"action":"version"}' http://[::1]:55000` (the `network_identifier` must be the beta genesis hash `5812D4BE635A93787B5EFCF02076B7F838A2FE52E803208AE212A1D0CE3545FF`) and `{"action":"representatives_online"}`. A rep only appears online after it has voted on a block, so send a test transaction first.

## Fixed total supply

Beta uses a **fixed total supply** instead of Nano's max-uint128 ledger constant: 100,000,000 WRD (10^8 nano × 10^30 raw = 10^38 raw units) held entirely by the genesis account at block height 1. The supply is wired through in three coordinated places:

- `nano/secure/network_params.cpp` — per-network `*_genesis_balance_data` constants select the genesis amount (`dev`, `live`, `test` keep the max uint128; only `beta` is fixed). `ledger_constants::genesis_amount` drives the genesis sideband balance, the seeded account balance and representative weight in `nano::ledger::seed_genesis` (`nano/secure/ledger.cpp`), and the rep-weight consistency check (`nano/secure/rep_weights.cpp`).
- `nano/nano_node/entry.cpp` — `--debug_bootstrap_generate` accepts `--balance <raw units>`; when given, it emits a single open block carrying the full balance and skips the 8-year distribution sequence.
- `scripts/cmd/generate-genesis` — `--supply` (default 100,000,000 nano) is multiplied by 10^30 and passed as `--balance`, and it rewrites the `beta_genesis_balance_data` constant.

Note: PoW generation is non-deterministic, so regenerating the genesis produces a new block hash and a new `network_identifier`; every node must re-initialize its data directory from the freshly built binary. Never mix data directories across genesis regenerations.

Account addresses use `wyrd_` across the node, wallet API, and browser. The Nano address payload and checksum are unchanged; `nano_` and `xrb_` are not accepted wallet addresses. Replacing a prefix does not move funds or make a signature network-specific. The wallet API does not use Nano's peer wire IDs. The node RPC `version.network_identifier` is the **genesis block hash**, which is unchanged for dev and must be different for the production network.

## Before any public launch

1. **Create independent genesis and epoch signers.** Generate and safeguard new keys offline, separately for production and any public test network. Commit only public keys and the signed genesis block (including valid work). Replace the upstream genesis data and epoch authority, choose the supply and distribution, and verify the expected genesis hash on every node. Decide whether shared signature rules are sufficient for your replay model; a text prefix and P2P header do not domain-separate signed blocks or votes.

   ### Production Genesis Setup Checklist

   - [ ] Store genesis private key in Hardware Security Module (HSM)
   - [ ] Create encrypted backup of genesis private key (stored in multiple locations)
   - [ ] Never share genesis private key publicly
   - [ ] Implement key rotation plan for epoch signers
   - [ ] Update `nano/secure/network_params.cpp` with production genesis data
   - [ ] Set supply to appropriate initial amount via the `generate-genesis` script's `--supply` (fixed total supply; e.g., 10,000,000,000 for 10B) and rebuild the node
   - [ ] Configure epoch signers for future network upgrades
   - [ ] Set up validator nodes with proper key distribution
   - [ ] Test genesis on testnet first
   - [ ] Verify genesis block hash and signature
   - [ ] Create backup of genesis private key
   - [ ] Deploy genesis to production environment
   - [ ] Monitor network stability for first 24 hours
   - [ ] Delegate initial stake to validators (fixed-supply genesis holds the full amount in the genesis account; stake is delegated post-launch, not distributed in genesis blocks)
   - [ ] Set up monitoring and alerting
   - [ ] Prepare epoch signer key rotation schedule
   - [ ] Document genesis parameters for future reference
   - [ ] Ensure network_id is set correctly
   - [ ] Configure proper work difficulty for production
   - [ ] Set up RPC endpoints with proper authentication
   - [ ] Configure node discovery and bootstrap peers
   - [ ] Establish consensus parameters
   - [ ] Generate epoch signer keys for epoch 1, 2, 3, etc.
   - [ ] Distribute epoch signer keys to validators
   - [ ] Implement key rotation schedule
   - [ ] Test epoch transitions in testnet
   - [ ] Genesis block validates correctly
   - [ ] Network can bootstrap from genesis
   - [ ] Block production works
   - [ ] Block validation works
   - [ ] Transaction processing works
   - [ ] Consensus mechanisms work
   - [ ] No forks occur on genesis
   - [ ] Document rollback procedures
   - [ ] Test emergency key rotation
   - [ ] Prepare disaster recovery plan
   - [ ] Document incident response procedures

   ### Source Code Modification Guide (nano/secure/network_params.cpp)

   #### Step 1: Add custom genesis data

   Find the genesis data section (around line 25-30) and add your network:

   ```cpp
   // Add your custom genesis data for LIVE network
   char const * live_genesis_data = R"%%%({YOUR_GENESIS_JSON})%%%";
   
   // Update the test_genesis_data constant
   std::string const test_genesis_data = nano::env::get ("WYRDCOIN_LIVE_GENESIS").value_or (live_genesis_data);
   ```

   #### Step 2: Modify ledger_constants constructor

   Find the section that handles network type selection (around line 180-210) and add your network case:

   ```cpp
   case nano::network_type::nano_live_network:
   {
       genesis = nano_live_genesis;
       epoch_v2_signer = nano::account::from_account ("wyrd_3qb6o6i1tkzr6jwr5s7eehfxwg9x6eemitdinbpi7u8bjjwsgqfj4wzser3x");
       // OR use your custom epoch signer:
       // epoch_v2_signer = epoch_v2_signer; // Your production epoch signer key
   }
   break;
   ```

   #### Step 3: Add epoch signer for production

   Add to the beginning of ledger_constants constructor:

   ```cpp
   // Add to the beginning of ledger_constants constructor
   nano::account live_account_signer;
   nano::random_pool::generate_block(live_account_signer.bytes.data(), live_account_signer.bytes.size());
   ```

   Or use a deterministic key:

   ```cpp
   char const * live_signer_data = "<YOUR_SIGNER_PRIVATE_KEY>";
   nano::keypair live_genesis_signer(live_signer_data);
   live_account_signer = live_genesis_signer.pub;
   ```

   #### Step 4: Recompile

   ```bash
   cd ${WYRDCOIN_REPO_ROOT}/node/nano-node
   rm -rf CMakeCache.txt CMakeFiles
   cmake .
   make -j$(nproc)
   ```

   #### Step 5: Test Genesis

   ```bash
   cd ${WYRDCOIN_REPO_ROOT}/node/nano-node
   ./nano_node --network live --data_path /tmp/live_test --initialize
   ```

   #### Important Notes

   1. **Network Type Names:**
      - dev → nano_dev_network
      - test → nano_test_network
      - beta → nano_beta_network
      - live → nano_live_network

   2. **Account Address Format:**
      - Must start with "wyrd_" prefix
      - Account address = public key (hex)

   3. **Epoch Signer Configuration:**
      - For dev/test: Use genesis_key.pub as epoch_v2_signer
      - For prod: Generate separate epoch signer keys

   4. **Supply Calculation:**
      - Beta carries a fixed total supply (default 100,000,000 WRD) set via the `generate-genesis` script's `--supply` / the `beta_genesis_balance_data` constant; the full amount sits in the genesis account and no distribution blocks are emitted
      - dev/live/test keep the max uint128 ledger constant
      - The ledger consistency check (`nano/secure/ledger.cpp`) rejects any data directory whose balances do not sum to `genesis_amount`
2. **Stand up network infrastructure.** Run WYRDCOIN seeds and voting representatives, delegate enough initial stake to confirm transactions, and configure bootstrap from this ledger only. Upstream seed, representative, and bootstrap-weight defaults have been removed; default data directories are separate. Choose deployment ports that do not conflict with upstream nodes and keep RPC private. Verify work thresholds, confirmation quorum, and recovery from a fresh node before enabling non-dev daemons.
3. **Pin the backend to the intended ledger.** Check the expected RPC genesis hash before reporting readiness or submitting transactions. Test a multi-node bootstrap and confirmation plus the wallet send/receive flow against a freshly built fork. Confirm upstream peers are rejected.
4. **Plan the cutover.** No existing wallets or ledger state are migrated by this change. Use fresh databases for disposable dev installs.
The node fork is published at `git@github.com:WYRDCOIN/node.git` and pinned as a submodule. Fresh checkouts need SSH access to that repository. For an existing checkout, run `git submodule sync -- node/nano-node` before updating the submodule.
