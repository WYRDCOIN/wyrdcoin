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
2. **Stand up network infrastructure.** Run WYRDCOIN seeds and voting representatives, delegate enough initial stake to confirm transactions, and configure bootstrap from this ledger only. Upstream seed, representative, and bootstrap-weight defaults have been removed; default data directories are separate. Choose deployment ports that do not conflict with upstream nodes and keep RPC private. Verify work thresholds, confirmation quorum, and recovery from a fresh node before enabling non-dev daemons.
3. **Pin the backend to the intended ledger.** Check the expected RPC genesis hash before reporting readiness or submitting transactions. Test a multi-node bootstrap and confirmation plus the wallet send/receive flow against a freshly built fork. Confirm upstream peers are rejected.
4. **Plan the cutover.** No existing wallets or ledger state are migrated by this change. Use fresh databases for disposable dev installs.
5. **Publish the fork.** This project pins the local node commit. Push that commit to a WYRDCOIN-controlled repository and update `.gitmodules` to use it. Until then, a fresh checkout cannot fetch the pinned commit from the upstream Nano remote.
