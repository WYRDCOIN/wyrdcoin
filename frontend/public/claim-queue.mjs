import {copy} from './copy.mjs';
import {apiRequest} from './api.mjs';
import {claimOutcomeUnknown, prepareClaim, publishClaim} from './claim-api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {fetchIncomingPage, readWalletFunds} from './incoming.mjs';
import {createWalletSigner} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';

const unlockMs = 60_000;
const pollMs = 15_000;

export function createClaimQueue({status, stop, beginOperation, refreshWallet, requestPassphrase, onLockChange = () => {}}) {
  let accountId, enabled, session, active, poll;

  function render() {
    stop.hidden = !session;
    onLockChange(!session?.ready);
  }

  function lock(message) {
    const previous = session;
    session = undefined;
    clearTimeout(previous?.timer);
    clearTimeout(poll);
    previous?.controller.abort();
    if (message) status.textContent = message;
    render();
  }

  function setAccount(id) {
    const previous = active;
    active = undefined;
    previous?.controller.abort();
    previous?.release();
    accountId = id;
    enabled = false;
    status.textContent = '';
    lock();
  }

  function setEnabled(value) {
    enabled = value;
    if (!enabled && session) lock(copy.autoClaimDisabled);
  }

  function begin(explicit = false) {
    if ((!enabled && !explicit) || !accountId || active) return;
    const release = beginOperation();
    if (!release) return;
    active = {release, accountId, controller: new AbortController()};
    render();
    return active;
  }

  function schedule() {
    clearTimeout(poll);
    if (!enabled || !session?.ready) return;
    poll = setTimeout(() => {
      const operation = begin();
      if (operation) void drain(operation, session, {automatic: true});
      else schedule();
    }, pollMs);
  }

  function finish(operation) {
    if (active !== operation) return;
    active = undefined;
    operation.release();
    render();
    schedule();
  }

  function armTimeout(unlocked, message) {
    clearTimeout(unlocked.timer);
    unlocked.deadline = Date.now() + unlockMs;
    unlocked.timer = setTimeout(() => lock(message), unlockMs);
  }

  function checkUnlocked(unlocked) {
    if (session === unlocked && Date.now() >= unlocked.deadline) lock(copy.walletLockTimedOut);
    unlocked.controller.signal.throwIfAborted();
  }

  async function drain(operation, unlocked, {automatic = false, initial, target, selected, single = false} = {}) {
    const {accountId, controller: {signal}} = operation;
    const local = AbortSignal.any([signal, unlocked.controller.signal]);
    let accepted = 0, previous = initial?.previous, publishing = false, unknown = false, summary, reached = false;
    try {
      checkUnlocked(unlocked);
      let balance = initial?.balance;
      if (balance == null) {
        const wallet = await apiRequest('/wallet', {signal: local});
        local.throwIfAborted();
        const funds = readWalletFunds(wallet?.accounts?.[0], accountId);
        balance = funds.balance;
        if (target != null && BigInt(funds.total) < target) throw new Error('Insufficient funds.');
      }
      for (;;) {
        checkUnlocked(unlocked);
        if (target != null && BigInt(balance) >= target) {
          reached = true;
          break;
        }
        const {incoming} = selected ? {incoming: [selected]} : await fetchIncomingPage(accountId, '', local);
        selected = undefined;
        if (incoming.length === 0) {
          if (automatic && !accepted) return finish(operation);
          break;
        }
        checkUnlocked(unlocked);
        status.textContent = copy.preparingNextClaim(accepted);
        const {prepared, review, deadline} = await prepareClaim(accountId, balance, incoming[0], local, previous);
        checkUnlocked(unlocked);
        if (Date.now() >= deadline) throw new Error('Claim expired.');
        const claimSignal = AbortSignal.any([local, AbortSignal.timeout(Math.max(0, Math.min(deadline - Date.now(), 2_147_483_647)))]);
        const signature = await unlocked.signer.signClaim(prepared.block, prepared.work_root, review);
        claimSignal.throwIfAborted();
        status.textContent = copy.generatingClaimWork(accepted);
        const work = await generateWorkLocally(prepared.work_root, prepared.work_threshold, claimSignal);
        checkUnlocked(unlocked);
        claimSignal.throwIfAborted();
        if (Date.now() >= deadline) throw new Error('Claim expired.');
        publishing = true;
        status.textContent = copy.publishingClaim(accepted);
        // Cancel local work, not a POST already sent. Reconcile its result first.
        previous = await publishClaim(accountId, prepared.claim_id, signature, work, signal);
        publishing = false;
        accepted++;
        // The dashboard is confirmed-only; build on our last accepted frontier.
        balance = prepared.block.balance;
        if (single) break;
      }
      summary = accepted ? copy.claimsAcceptedSummary(accepted) :
        reached ? copy.fundingAlreadyCovered : copy.noClaimableTransfers;
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      unknown = publishing && claimOutcomeUnknown(error);
      const reason = unknown ? copy.claimOutcomeUnknown : local.aborted ? copy.claimWalletLocked :
        copy.claimInterrupted;
      summary = copy.claimsAccepted(accepted, reason);
      lock();
    }
    if (signal.aborted) return;
    status.textContent = copy.refreshingWallet(summary);
    try {
      const balance = await refreshWallet(accountId, signal, unknown);
      signal.throwIfAborted();
      status.textContent = unknown ? copy.unknownClaimReconciled(summary) : summary;
      finish(operation);
      return {reached, balance, previous};
    } catch {
      if (signal.aborted) return;
      lock(copy.claimRefreshFailed(summary));
      // Keep writes blocked until the page reloads with an up-to-date snapshot.
      return {needsReload: true};
    }
  }

  async function openSigner(unlocked, account, backup, passphrase) {
    const signer = createWalletSigner(unlocked.controller.signal);
    const opening = signer.unlock(account, backup, passphrase);
    passphrase = '';
    await opening;
    checkUnlocked(unlocked);
    Object.assign(unlocked, {signer, ready: true});
    armTimeout(unlocked, copy.walletLockTimedOut);
    render();
    return signer;
  }

  async function authorize(operation, passphrase, options) {
    lock();
    const unlocked = session = {controller: new AbortController()};
    const {signal} = unlocked.controller;
    const clearPassphrase = () => { passphrase = ''; };
    signal.addEventListener('abort', clearPassphrase, {once: true});
    armTimeout(unlocked, copy.claimUnlockTimedOut);
    status.textContent = copy.unlockingWallet;
    render();
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      checkUnlocked(unlocked);
      if (backup?.account_id !== operation.accountId || backup.encrypted_key == null) {
        lock(copy.claimBackupMissing);
        return finish(operation);
      }
      const opening = openSigner(unlocked, operation.accountId, backup.encrypted_key, passphrase);
      clearPassphrase();
      await opening;
    } catch (error) {
      if (!signal.aborted && error.status !== 401) {
        lock(error.code === 'backup-unlock-failed' ? copy.claimWrongPassphrase : copy.claimUnlockFailed);
      }
      return finish(operation);
    } finally {
      clearPassphrase();
      signal.removeEventListener('abort', clearPassphrase);
    }
    try {
      return await drain(operation, unlocked, options);
    } finally {
      if (!enabled && session === unlocked) lock();
    }
  }

  async function requestClaim(selected, trigger) {
    if (!globalThis.isSecureContext || typeof Worker !== 'function') {
      status.textContent = copy.claimBrowserRequired;
      return;
    }
    const operation = begin(true);
    if (!operation) return;
    const {signal} = operation.controller;
    const title = selected ? copy.claimIncomingTransfer : copy.claimAllIncomingFunds;
    const description = selected ? (enabled ?
      copy.autoClaimDescription(selected.amount, selected.reference) :
      copy.manualClaimDescription(selected.amount, selected.reference)) : undefined;
    let passphrase = await requestPassphrase({title, description, action: selected ? copy.claim : copy.claimAll}, signal);
    if (signal.aborted || !passphrase) {
      finish(operation);
      if (!signal.aborted && trigger?.isConnected) trigger.focus();
      return;
    }
    status.focus?.();
    const opening = authorize(operation, passphrase, {selected, single: Boolean(selected && !enabled)});
    passphrase = '';
    return opening;
  }

  // The send view already holds the page's write lease. Borrow it through
  // reconciliation without letting a stop request abort an in-flight POST.
  async function drainForSend(account, signal, options) {
    if (account !== accountId || active || !session?.ready) return;
    const controller = new AbortController();
    const abort = () => controller.abort();
    signal.throwIfAborted();
    signal.addEventListener('abort', abort, {once: true});
    const operation = active = {accountId, controller, release() {}};
    try {
      return await drain(operation, session, options);
    } finally {
      signal.removeEventListener('abort', abort);
    }
  }

  async function unlockForSend(account, backup, passphrase, signal) {
    signal.throwIfAborted();
    if (account !== accountId || active) throw new Error('Wallet changed.');
    lock();
    const unlocked = session = {controller: new AbortController()};
    const local = unlocked.controller.signal;
    const abort = () => { if (session === unlocked) lock(); };
    signal.addEventListener('abort', abort, {once: true});
    armTimeout(unlocked, copy.walletLockTimedOut);
    render();
    try {
      const opening = openSigner(unlocked, account, backup, passphrase);
      passphrase = '';
      const signer = await opening;
      return {signer, signal: local, lock: abort};
    } catch (error) {
      abort();
      throw error;
    } finally {
      signal.removeEventListener('abort', abort);
    }
  }

  stop.addEventListener('click', () => lock(copy.claimStopped));
  setAccount();
  return {setAccount, setEnabled, requestClaim, unlockForSend,
    autoClaimEnabled: () => Boolean(enabled),
    claimForSend: (account, signal, target) => drainForSend(account, signal, {target}),
    afterSend: (account, signal, initial) => enabled && drainForSend(account, signal, {initial, automatic: true}),
    reset: () => setAccount()};
}
