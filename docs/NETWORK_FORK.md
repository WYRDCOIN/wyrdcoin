# WYRDCOIN network fork

The fork currently supports **local development only**. Use the bundled node source with `--network dev`, a fresh node data directory, and a separate development wallet database. Do not expose dev RPC or peering to the Internet. The dev genesis and voting key are public fixtures; they must never secure real balances. The node CLI refuses to start non-dev daemons until independent genesis and epoch signers are configured.

| Profile | P2P header ID | Status |
| --- | --- | --- |
| `dev` | `WD` (`0x5744`) | Local testing |
| `beta` | `WB` (`0x5742`) | Reserved |
| `live` | `WL` (`0x574C`) | Reserved |
| `test` | `WT` (`0x5754`) | Reserved |

Account addresses use `wyrd_` across the node, wallet API, and browser. The Nano address payload and checksum are unchanged; `nano_` and `xrb_` are not accepted wallet addresses. Replacing a prefix does not move funds or make a signature network-specific. The wallet API does not use Nano's peer wire IDs. The node RPC `version.network_identifier` is the **genesis block hash**, which is unchanged for dev and must be different for the production network.

## Before any public launch

1. **Create independent genesis and epoch signers.** Generate and safeguard new keys offline, separately for production and any public test network. Commit only public keys and the signed genesis block (including valid work). Replace the upstream genesis data and epoch authority, choose the supply and distribution, and verify the expected genesis hash on every node. Decide whether shared signature rules are sufficient for your replay model; a text prefix and P2P header do not domain-separate signed blocks or votes.

   ### Production Genesis Setup Checklist

   - [ ] Store genesis private key in Hardware Security Module (HSM)
   - [ ] Create encrypted backup of genesis private key (stored in multiple locations)
   - [ ] Never share genesis private key publicly
   - [ ] Implement key rotation plan for epoch signers
   - [ ] Update `nano/secure/network_params.cpp` with production genesis data
   - [ ] Set supply to appropriate initial amount (e.g., 10,000,000,000 for 10B nano)
   - [ ] Configure epoch signers for future network upgrades
   - [ ] Set up validator nodes with proper key distribution
   - [ ] Test genesis on testnet first
   - [ ] Verify genesis block hash and signature
   - [ ] Create backup of genesis private key
   - [ ] Deploy genesis to production environment
   - [ ] Monitor network stability for first 24 hours
   - [ ] Distribute supply to validators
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
      - genesis_balance = supply
      - Distribution blocks will reduce balance
      - Ensure sufficient supply for network launch
2. **Stand up network infrastructure.** Run WYRDCOIN seeds and voting representatives, delegate enough initial stake to confirm transactions, and configure bootstrap from this ledger only. Upstream seed, representative, and bootstrap-weight defaults have been removed; default data directories are separate. Choose deployment ports that do not conflict with upstream nodes and keep RPC private. Verify work thresholds, confirmation quorum, and recovery from a fresh node before enabling non-dev daemons.
3. **Pin the backend to the intended ledger.** Check the expected RPC genesis hash before reporting readiness or submitting transactions. Test a multi-node bootstrap and confirmation plus the wallet send/receive flow against a freshly built fork. Confirm upstream peers are rejected.
4. **Plan the cutover.** No existing wallets or ledger state are migrated by this change. Use fresh databases for disposable dev installs.
The node fork is published at `git@github.com:WYRDCOIN/node.git` and pinned as a submodule. Fresh checkouts need SSH access to that repository. For an existing checkout, run `git submodule sync -- node/nano-node` before updating the submodule.
