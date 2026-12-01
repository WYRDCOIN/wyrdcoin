# WYRDCOIN Backend Implementation Plan

## Overview
This document provides a step-by-step implementation plan for the WYRDCOIN backend API. Each step is designed to be completed incrementally with immediate testing and validation.

**Goal:** Build a Go backend API that can run locally, integrate with Nano blockchain, and provide wallet management functionality.

**Tech Stack:**
- Language: Go (Golang)
- Database: SQLite
- Blockchain: Nano RPC
- Authentication: Discord OAuth2

---

## Phase 0: Project Setup & Foundation

### Step 0.1: Set Up Testing Infrastructure
- [x] Create `go.mod` file with module name `github.com/wyrdcoin/backend`
- [x] Add initial Go version constraint
- [x] Create `tests/` directory for test files
- [x] Create `tests/test_helpers.go` with test utilities
- [x] Create `tests/test_main.go` with test main function
- [x] Verify setup with `go test -v ./tests/`

### Step 0.2: Set Up Testing Framework
- [x] Add testing dependencies (`testing`, `httptest` built-in)
- [x] Create `tests/test_main.go` with test main function
- [x] Verify setup with `go test -v ./tests/`

### Step 0.3: Create Project Structure
- [x] Create directory structure:
  - `internal/api/` - API handlers and routes
  - `internal/db/` - Database layer
  - `internal/blockchain/` - Nano blockchain integration
  - `internal/auth/` - Authentication (Discord OAuth)
  - `internal/config/` - Configuration management
  - `internal/models/` - Data models
  - `internal/services/` - Business logic
  - `handlers/` - HTTP handlers
  - `middleware/` - HTTP middleware
  - `config/` - Config files
  - `scripts/` - Utility scripts
- [x] Create empty files in each directory for organization

### Step 0.4: Create Main Entry Point
- [x] Create `main.go` with:
  - Package declaration and imports
  - Config loading function stub
  - Database connection stub
  - API router initialization stub
  - HTTP server startup stub
  - Error handling setup
- [x] Add basic logging to main.go
- [x] Create test for main.go startup
- [x] Run with `go run main.go` (should fail gracefully with errors)

### Step 0.5: Create Configuration Management
- [x] Create `internal/config/config.go` with:
  - Config struct with all necessary fields (database, nano RPC, discord, server)
  - Config loading from file (ENV) or environment variables
  - Config validation
  - Default values
- [x] Create `.env.example` with sample configuration
- [x] Add test for config loading

### Step 0.6: Set Up Logging
- [x] Create `internal/logging/logger.go` with:
  - Logger initialization function (`New`, `NewLogger`)
  - File and console output options (`LOG_FILE`, `LOG_CONSOLE`)
  - Log levels (debug, info, warn, error)
- [x] Update main.go to use logger
- [x] Create test for logger initialization

### Step 0.7: Create Error Handling Package
- [x] Create `internal/errors/errors.go` with:
  - Custom error type
  - HTTP error responses
  - Error constants and codes
- [x] Update main.go to use custom errors
- [x] Create test for error handling

### Step 0.8: Set Up Build Commands (Makefile)
- [x] Create `Makefile` with:
  - `make build` - Build the application
  - `make run` - Run the application
  - `make test` - Run tests
  - `make clean` - Clean build artifacts
  - `make dev` - Development mode

### Step 0.9: Add Test Scripts
- [x] Create `scripts/test.sh` with:
  - Test execution
  - Coverage reporting
  - Cleanup
- [x] Run test script to verify setup

### Step 0.10: Create Test Infrastructure
- [x] Create `tests/test_setup.go` with:
  - Test database setup
  - Test config setup
  - Test cleanup
- [x] Verify tests run with `go test -v ./...`

---

## Phase 1: Database Layer

### Step 1.1: Set Up SQLite Dependencies
- [x] Add SQLite driver: `github.com/mattn/go-sqlite3`
- [x] Add `github.com/golang-migrate/migrate/v4` for migrations
- [x] Create `go.sum` verification
- [x] Run `go mod tidy`

### Step 1.2: Create Database Models
- [x] Create `internal/models/user.go` with User struct:
  - ID, DiscordID, Email, NanoAccount, CreatedAt, UpdatedAt
- [x] Create `internal/models/wallet.go` with Wallet struct (multiple wallets per user)
- [x] Create `internal/models/transaction.go` with Transaction struct:
  - ID, UserID, Hash (other on-chain details are derived from Nano RPC)
- [x] Create unit tests for models

### Step 1.3: Implement Database Connection
- [x] Create `internal/db/connection.go` with:
  - Database initialization function
  - Connection pool configuration
  - Error handling
- [x] Create test for database connection

### Step 1.4: Create Schema Migrations
- [x] Create `internal/db/migrations/migrate.go` with:
  - Migration runner
  - Initial schema creation (users, transactions tables)
  - Indexes for common queries
- [x] Create test for migration execution

### Step 1.5: Implement Repository Layer
- [x] Create `internal/db/repositories/user_repository.go` with:
  - GetUserByID, GetUserByDiscordID
  - CreateUser, UpdateUser
  - UserExistsByDiscordID
- [x] Create `internal/db/repositories/transaction_repository.go` with:
  - GetTransactionsByUser
  - GetTransactionByID
  - CreateTransaction
  - GetTransactionByHash
- [x] Create tests for repositories

### Step 1.6: Add Database Service
- [x] Create `internal/db/service.go` with:
  - Database initialization wrapper
  - Dependency injection setup
  - Error propagation
- [x] Create test for database service

---

## Phase 2: Nano Blockchain Integration

### Step 2.1: Set Up Nano RPC Client
- [x] Create `internal/blockchain/client.go` with:
  - Nano RPC client struct
  - RPC endpoint configuration
  - HTTP client with timeout
- [x] Create test for client initialization

### Step 2.2: Implement Account Management
- [x] Create `internal/blockchain/accounts.go` with:
  - GetAccountBalance
  - GetAccountHistory
  - GetAccountInfo
  - CheckAccountExists
- [x] Create tests for account functions

### Step 2.3: Implement Transaction Functions
- [x] Create `internal/blockchain/transactions.go` with:
  - SendTransaction (with supplied work; generation is handled in Step 2.4)
  - GetTransactionStatus
  - GetBlock
  - VerifyBlock
- [x] Create tests for transaction functions

### Step 2.4: Add Work Generation
- [x] Create `internal/blockchain/work.go` with:
  - GenerateWork function
  - Validate work hash
  - Work timeout configuration
- [x] Create tests for work generation

### Step 2.5: Create Blockchain Service
- [x] Create `internal/blockchain/service.go` with:
  - Service initialization
  - Connection management
  - Error handling
  - Health check function
- [x] Create test for blockchain service

### Step 2.6: Validate Blockchain Service Against the Local Nano Node (Gate)
- [x] Start the local Nano node with RPC enabled and confirm its configured RPC bind address/port (`[::1]:45000`)
- [x] Set `NANO_RPC_URL` to the node's actual RPC endpoint (`http://[::1]:45000`; do not use the backend API port `8080`)
- [x] Run a real-node integration check that constructs the blockchain service and calls `HealthCheck`; expect a successful `version` RPC response with at least one version field
- [x] Record the endpoint and node version tested; do not record secrets or submit transactions for this check (endpoint: `http://[::1]:45000`; successful `version` response; command output did not expose the node's version values)
- [x] Resolve any RPC compatibility/connectivity issue and rerun the check before proceeding to Phase 3 (integration check passed)

Suggested validation from `backend/`:
```sh
NANO_RPC_URL='http://[::1]:45000' go test -tags=integration ./internal/blockchain -run TestLocalNodeHealthCheck -v
```

The integration test is explicitly opt-in with the `integration` build tag so ordinary unit tests do not require a running node. It calls only the read-only `version` RPC action. The checked-in node configuration has RPC disabled by default, so enable it in the node's local configuration before running this check.

**Validation status:** passed against the locally running Nano node at `http://[::1]:45000` using `make test-blockchain-integration`. The service received a successful version response. The test output does not expose version values; query the node directly if recording the exact version is required.

---

## Phase 3: Authentication (Discord OAuth)

### Step 3.1: Set Up Discord Dependencies
- [x] Add `golang.org/x/oauth2` for OAuth2 flow
- [x] Add session management library or use standard library `net/http` sessions
- [x] Add http-client for Discord API

### Step 3.2: Create Auth Models
- [x] Create `internal/models/discord_user.go` with:
  - DiscordID, Username, Avatar, Verified, CreatedAt
  - Session token fields (sessionToken, tokenExpiry)
- [x] Create test for Discord user models

### Step 3.3: Implement OAuth Flow
- [x] Create `internal/auth/oauth.go` with:
  - Discord OAuth client setup
  - Authorization URL generation
  - Token exchange
  - User info fetching
- [x] Create tests for OAuth flow (mock responses)
- [x] Create `internal/auth/session.go` with:
  - Session token generation (secure random)
  - Session storage (in-memory or database-backed)
  - Session validation
  - Token expiry management
- [x] Add login/logout session handling

### Step 3.4: Create Session Token Management
- [x] Create `internal/auth/session.go` with:
  - Session token generation (cryptographically secure random)
  - Session storage (in-memory cache + database for persistence)
  - Session validation against stored data
  - Application session expiry handling
  - Session cleanup for expired tokens
  - Store only a hash of the application session token
- [x] Create tests for session token handling
- [x] Use Discord OAuth tokens only during login profile lookup; do not persist or refresh them

### Step 3.5: Implement Auth Middleware
- [x] Create `middleware/auth.go` with:
  - Session token validation middleware (extract and validate session from request)
  - Authorization checks using session context
  - Request context binding with user data
  - Logout/session invalidation support
- [x] Create tests for auth middleware

---

## Phase 4: API Endpoints - User Management

### Step 4.1: Create Base Handler
- [x] Create `handlers/base_handler.go` with:
  - Base handler struct
  - JSON response helpers
  - Error response helpers
- [x] Create test for base handler responses

### Step 4.2: Implement Auth Handler
- [x] Create `handlers/auth_handler.go` with:
  - Login endpoint handler
  - Register endpoint handler
  - Logout endpoint handler
  - Refresh token handler (renews WYRDCOIN sessions only; Discord OAuth tokens are not persisted/refreshed)
- [x] Create tests for auth handlers

### Step 4.3: Create Auth Routes
- [x] Create `internal/api/routes.go` with:
  - Auth routes (GET /auth/login, GET /auth/register, POST /auth/logout, POST /auth/refresh)
  - Protected routes prefix
- [x] Create test for auth routes

### Step 4.4: Implement User Service
- [x] Create `internal/services/user_service.go` with:
  - GetUserByID
  - GetUserByDiscordID
  - CreateUserFromDiscord
  - UpdateUser
- [x] Create tests for user service

---

## Phase 5: API Endpoints - Wallet

### Step 5.1: Create Wallet Service
- [x] Create `internal/services/wallet_service.go` with:
  - GetBalance
  - GetTransactionHistory
  - GetWalletInfo
- [x] Create tests for wallet service

### Step 5.2: Implement Wallet Overview and History Handlers
- [x] Create `handlers/wallet_handler.go` with:
  - GET /wallet overview handler returning an `accounts` array with the user's Nano account address as each sendable `id` and its balance
  - GET /wallet/{accountId}/history handler with ownership validation and bounded, cursor-based pagination
- [x] Create tests for wallet handlers, including pagination validation, Nano `previous` cursor translation to API `next`, and account ownership

### Step 5.3: Create Wallet Routes
- [x] Add authenticated wallet routes to `internal/api/routes.go`:
  - GET /wallet (account address and balance for the signed-in user)
  - GET /wallet/{accountId}/history (paginated on-chain transaction history for an owned Nano account)
- [x] Create tests for wallet routes, including authentication, method enforcement, and unowned-account rejection
- [x] Verify Nano `account_history` cursor semantics against the official RPC docs; expose it as an API `next` cursor

---

## Phase 6: API Endpoints - Transfers

### Step 6.1: Implement Transfer Service
- [x] Create `internal/services/transfer_service.go` with:
  - ValidateTransfer (including local Nano recipient format/checksum validation)
  - GenerateWork
  - PrepareTransfer (validate intent, capture frontier/balance, and create a short-lived unsigned block template with an opaque transfer ID)
  - SubmitPreparedTransfer (accept client-generated work and signature; verify owner, expiry, single use, and current frontier before submission)
  - RecordTransaction
  - VerifyTransaction
- [x] Create tests for transfer service

### Step 6.2: Implement Transfer Handler
- [x] Create `handlers/transfer_handler.go` with:
  - POST /wallet/{accountId}/transfer/prepare handler returning a server-prepared unsigned block template
  - POST /wallet/{accountId}/transfer handler accepting only transfer ID, client-generated signature, and work
  - Strict input validation and bounded JSON bodies
  - Safe error handling, including expired/replayed intent conflicts
  - Transaction recording through the transfer service
- [x] Create tests for preparation and submission handlers

### Step 6.3: Create Transfer Routes
- [x] Add authenticated prepare and submit routes to `internal/api/routes.go`:
  - POST /wallet/{accountId}/transfer/prepare
  - POST /wallet/{accountId}/transfer
- [x] Create route tests covering authentication, method enforcement, and dispatch

### Step 6.4: Add Transaction Validation
- [x] Implement balance check before transfer preparation
- [x] Implement recipient address validation
- [x] Implement positive integer raw-unit amount validation

---

## Phase 7: Error Handling & Middleware

### Step 7.1: Implement Rate Limiting
- [x] Create `middleware/ratelimit.go` with:
  - Bounded in-memory rate limiter keyed by direct peer IP
  - Token bucket algorithm
  - Rate limit headers and JSON `429` responses with `Retry-After`
- [x] Create tests for rate limiter

Apply the middleware to the server handler during Phase 8 wiring. It ignores forwarded headers, so clients sharing a reverse proxy also share a bucket unless client identity is resolved at a trusted boundary.

### Step 7.2: Implement Request Logging
- [x] Create `middleware/logging.go` with:
  - Request logging middleware using the configured backend logger
  - Response time and final status tracking
  - Structured fields using route patterns rather than raw URLs
- [x] Create tests for logging middleware

Apply request logging outside the router and rate limiter during Phase 8 wiring so rejected requests are also logged.

### Step 7.3: CORS Middleware (Skipped)
The web client and API will share one browser origin (the same scheme, host, and port), so no CORS middleware is needed. The web client should use relative API URLs. If the frontend and backend run on separate ports in development, use a development proxy to keep browser requests same-origin.

---

## Phase 8: Integration & Wiring

### Step 8.1: Update Main.go
- [x] Connect components in `main.go`: load config and logging, apply SQLite migrations, initialize Nano RPC, and register auth, wallet, and transfer routes with request logging and rate limiting.
- [x] Start the server and verify clean shutdown. Local smoke test used a fresh SQLite file and the local Nano endpoint (`http://[::1]:45000`); the existing `/health` stub returned `200`, and unauthenticated transfer preparation returned `401`. The Nano node passed the separate read-only RPC check.
- [x] Verify that an issued session cookie reaches protected wallet routes. The application test obtains a cookie from session refresh, reads a balance from a mock Nano node, and verifies that cross-origin cookie-authenticated writes and bearer-only authentication are rejected.

### Step 8.2: Create Health Check
- [x] Implement unauthenticated `GET /health` returning JSON (`200` when ready, `503` when a dependency is unavailable)
- [x] Ping SQLite
- [x] Verify Nano RPC with the read-only `version` action

Both checks run in parallel with a shared two-second timeout. The endpoint was smoke-tested with a fresh SQLite database and the local Nano node at `http://[::1]:45000`.

---

## Phase 9: Documentation & Polish

### Step 9.1: Add API Documentation
- [x] Create `docs/api.md` with:
  - Endpoint descriptions
  - Request/response examples
  - Error codes
  - Compatibility-sensitive JSON field names, types, and pagination behavior
  - Nano account-vs-wallet terminology and sendable public account identifiers

### Step 9.2: Add README
- [x] Update `README.md` with:
  - Build and local startup instructions
  - Link to the configuration and deployment notes in `.env.example`

---

## Phase 10: Testing & Validation

### Step 10.1: Implement Integration Tests
- [x] Verify SQLite migrations and persistence of users, sessions, and transactions across a database reopen.
- [x] Add opt-in, read-only blockchain client integration tests for account info, history, and block lookup on the local dev node (`make test-blockchain-integration`).
- [x] Exercise the authenticated API handlers over HTTP with the production router, SQLite, and a simulated node, including wallet overview and history pagination.
- [x] Verify the workflow from session refresh through transfer preparation, submission, transaction recording, replay rejection, and logout. Discord login is not part of this test; it starts with a seeded session.

### Step 10.2: Add E2E Tests
- [x] Create `tests/e2e/` and an opt-in `make test-e2e-live` target that builds and launches the backend with temporary SQLite and a local OAuth stub.
- [x] Verify the running backend rejects unauthenticated wallet access and an OAuth callback without a browser-bound state.
- [x] Test the user journey over HTTP: follow the OAuth redirects, open the wallet, prepare and submit a transfer, verify the new balance and history, and sign out. The wallet address is provisioned as a fixture because the API has no account enrollment endpoint.
- [x] Use real signing, work, and ledger writes on an isolated dev node (`make test-e2e-live`). Fail closed unless `version` returns both the expected network name and dev genesis hash. Keep Discord stubbed in automation; real sign-in is a manual browser smoke test.

### Step 10.3: Run Final Validation
- [ ] Execute `make test` to verify all tests pass
- [ ] Check coverage reports
- [ ] Run E2E test scenarios
---

## Final State Checklist

When complete, the backend should be able to:

- [ ] Start with `make run` or `go run main.go`
- [ ] Connect to Nano RPC node (localhost:8080)
- [ ] Initialize SQLite database with schema
- [ ] Accept Discord OAuth authentication
- [ ] Return user balance via API
- [ ] Process transfers (with work generation)
- [ ] Log all operations
- [ ] Pass all tests with `make test` showing good coverage

---

## Testing Strategy

Testing is integrated throughout the implementation from the start:

1. **Phase 0**: Testing infrastructure is set up immediately with test infrastructure, build commands, and scripts
2. **Each Phase**: Individual tests written alongside implementation
3. **Integration**: Integration tests in Phase 10 verify complete workflows
4. **E2E**: End-to-end tests validate full user journeys

Key testing practices:
- Unit tests for each component
- Integration tests for database and blockchain layers
- Middleware tests for rate limiting and logging
- E2E tests for complete user flows
- Coverage reporting via `make test`

---

## Notes

- Each step includes testing as part of the step
- Build and test infrastructure is available from Step 0.1
- Dependencies are added as needed for each phase
- Documentation is updated incrementally
- Consider adding metrics/middleware for production later
