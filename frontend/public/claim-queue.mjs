import {copy} from './copy.mjs';
import {apiRequest} from './api.mjs';
import {claimOutcomeUnknown, prepareClaim, publishClaim} from './claim-api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {fetchIncomingPage, readWalletFunds} from './incoming.mjs';
import {createWalletSigner} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {clearWalletUnlock, readWalletUnlock, saveWalletUnlock} from './wallet-unlock.mjs';

const unlockAttemptMs = 60_000;
const pollMs = 15_000;

// Automatic acceptance is the only behavior: whenever the wallet is
// unlocked, pending incoming transfers are claimed without further input.
// The explicit unlock action exists to make accepting funds deliberate.
export function createClaimQueue({status, stop, beginOperation, refreshWallet, requestPassphrase, onLockChange = () => {}}) {
  let accountId, session, active, poll;

  function render() {
    stop.hidden = !session;
    onLockChange(!session?.ready);
  }

  function lock(preserveUnlock = false) {
    if (!preserveUnlock) clearWalletUnlock();
    const previous = session;
    session = undefined;
    clearTimeout(previous?.timer);
    clearTimeout(poll);
    previous?.controller.abort();
    render();
  }

  function setAccount(id, preserveUnlock = Boolean(id)) {
    const previous = active;
    active = undefined;
    previous?.controller.abort();
    previous?.release();
    accountId = id;
    status.textContent = '';
    lock(preserveUnlock);
    if (id) readWalletUnlock(id);
  }

  function begin() {
    if (!accountId || active) return;
    const release = beginOperation();
    if (!release) return;
    active = {release, accountId, controller: new AbortController()};
    render();
    return active;
  }

  function schedule(delay = pollMs) {
    clearTimeout(poll);
    if (!session?.ready) return;
    poll = setTimeout(() => {
      const operation = begin();
      if (operation) void drain(operation, session, {automatic: true});
      else schedule();
    }, delay);
  }

  function finish(operation) {
    if (active !== operation) return;
    active = undefined;
    operation.release();
    render();
    schedule();
  }

  function armTimeout(unlocked, deadline = Date.now() + unlockAttemptMs) {
    clearTimeout(unlocked.timer);
    unlocked.deadline = deadline;
    unlocked.timer = setTimeout(() => lock(), Math.max(0, deadline - Date.now()));
  }

  function ready(unlocked, signer, deadline) {
    checkUnlocked(unlocked);
    Object.assign(unlocked, {signer, ready: true});
    armTimeout(unlocked, deadline);
    checkUnlocked(unlocked);
    render();
  }

  async function restoreUnlock() {
    if (!accountId || session || !globalThis.isSecureContext || typeof Worker !== 'function') return;
    const record = readWalletUnlock(accountId);
    if (!record) return;
    const unlocked = session = {controller: new AbortController()};
    armTimeout(unlocked, Math.min(record.deadline, Date.now() + unlockAttemptMs));
    try {
      const signer = createWalletSigner(unlocked.controller.signal);
      const {deadline} = await signer.restore(accountId, record);
      ready(unlocked, signer, deadline);
      schedule(0);
    } catch {
      if (session === unlocked) lock();
    }
  }

  function retain(unlocked) {
    if (session !== unlocked || !unlocked.ready) return;
    if (Date.now() >= unlocked.deadline) return lock();
    if (unlocked.record) saveWalletUnlock(unlocked.record);
  }

  function checkUnlocked(unlocked) {
    if (session === unlocked && Date.now() >= unlocked.deadline) lock();
    unlocked.controller.signal.throwIfAborted();
  }

  async function drain(operation, unlocked, {automatic = false, initial, target} = {}) {
    const {accountId, controller: {signal}} = operation;
    const local = AbortSignal.any([signal, unlocked.controller.signal]);
    let accepted = 0, previous = initial?.previous, publishing = false, unknown = false, summary, reached = false, selected;
    try {
      checkUnlocked(unlocked);
      let balance = initial?.balance;
      if (automatic && balance == null) {
        // Most polls are empty. Only fetch the balance when there is something to accept.
        const {incoming} = await fetchIncomingPage(accountId, '', local);
        checkUnlocked(unlocked);
        if (!incoming.length) return finish(operation);
        selected = incoming[0];
      }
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
      lock();
      // Keep writes blocked until the page reloads with an up-to-date snapshot.
      return {needsReload: true};
    }
  }

  async function openSigner(unlocked, account, backup, passphrase) {
    const signer = createWalletSigner(unlocked.controller.signal);
    const opening = signer.unlock(account, backup, passphrase, true);
    passphrase = '';
    const {deadline, record} = await opening;
    unlocked.record = record;
    ready(unlocked, signer, deadline);
  }

  async function authorize(operation, passphrase, options) {
    lock();
    const unlocked = session = {controller: new AbortController()};
    const {signal} = unlocked.controller;
    const clearPassphrase = () => { passphrase = ''; };
    signal.addEventListener('abort', clearPassphrase, {once: true});
    armTimeout(unlocked);
    status.textContent = copy.unlockingWallet;
    render();
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      checkUnlocked(unlocked);
      if (backup?.account_id !== operation.accountId || backup.encrypted_key == null) {
        lock();
        return finish(operation);
      }
      const opening = openSigner(unlocked, operation.accountId, backup.encrypted_key, passphrase);
      clearPassphrase();
      await opening;
      retain(unlocked);
    } catch (error) {
      if (!signal.aborted && error.status !== 401) {
        lock();
      }
      return finish(operation);
    } finally {
      clearPassphrase();
      signal.removeEventListener('abort', clearPassphrase);
    }
    return drain(operation, unlocked, options);
  }

  function currentUnlock(account) {
    if (account !== accountId || !session?.ready) return;
    if (Date.now() >= session.deadline) {
      lock();
      return;
    }
    return session;
  }

  async function acceptPending(trigger) {
    if (!globalThis.isSecureContext || typeof Worker !== 'function') {
      status.textContent = copy.claimBrowserRequired;
      return;
    }
    const operation = begin();
    if (!operation) return;
    const {signal} = operation.controller;
    const options = {};
    const unlocked = currentUnlock(operation.accountId);
    if (unlocked) {
      status.focus?.();
      return drain(operation, unlocked, options);
    }
    let passphrase = await requestPassphrase({title: copy.unlockWalletToAccept, action: copy.acceptFunds}, signal);
    if (signal.aborted || !passphrase) {
      finish(operation);
      if (!signal.aborted && trigger?.isConnected) trigger.focus();
      return;
    }
    status.focus?.();
    const opening = authorize(operation, passphrase, options);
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

  function signerHandle(unlocked) {
    return {
      signer: unlocked.signer,
      signal: unlocked.controller.signal,
      lock: () => { if (session === unlocked) lock(); },
      retain: () => retain(unlocked),
    };
  }

  function borrowForSend(account) {
    if (active) return;
    const unlocked = currentUnlock(account);
    if (unlocked) return signerHandle(unlocked);
  }

  async function withWallet(trigger, action, {title, actionLabel} = {}) {
    if (!globalThis.isSecureContext || typeof Worker !== 'function') {
      status.textContent = copy.claimBrowserRequired;
      return;
    }
    const operation = begin();
    if (!operation) return;
    const {signal} = operation.controller;
    let passphrase = '';
    try {
      let unlocked = currentUnlock(operation.accountId);
      if (!unlocked) {
        passphrase = await requestPassphrase({title, action: actionLabel}, signal);
        if (signal.aborted || !passphrase) {
          finish(operation);
          if (!signal.aborted && trigger?.isConnected) trigger.focus();
          return;
        }
        const backup = await apiRequest(enrollmentPath, {signal});
        signal.throwIfAborted();
        if (backup?.account_id !== operation.accountId || backup.encrypted_key == null) {
          throw new Error('No matching wallet backup.');
        }
        unlocked = session = {controller: new AbortController()};
        armTimeout(unlocked);
        const opening = openSigner(unlocked, operation.accountId, backup.encrypted_key, passphrase);
        passphrase = '';
        await opening;
      }
      const localSignal = AbortSignal.any([signal, unlocked.controller.signal]);
      const result = await action({accountId: operation.accountId, signer: unlocked.signer, signal: localSignal});
      checkUnlocked(unlocked);
      retain(unlocked);
      finish(operation);
      return result;
    } catch (error) {
      if (!signal.aborted) lock();
      finish(operation);
      throw error;
    } finally {
      passphrase = '';
    }
  }

  async function unlockForSend(account, backup, passphrase, signal) {
    signal.throwIfAborted();
    if (account !== accountId || active) throw new Error('Wallet changed.');
    lock();
    const unlocked = session = {controller: new AbortController()};
    const abort = () => { if (session === unlocked) lock(); };
    signal.addEventListener('abort', abort, {once: true});
    armTimeout(unlocked);
    render();
    try {
      const opening = openSigner(unlocked, account, backup, passphrase);
      passphrase = '';
      await opening;
      return signerHandle(unlocked);
    } catch (error) {
      abort();
      throw error;
    } finally {
      signal.removeEventListener('abort', abort);
    }
  }

  stop.addEventListener('click', () => lock());
  render();
  return {setAccount, acceptPending, withWallet, unlockForSend, borrowForSend, restoreUnlock,
    claimForSend: (account, signal, target) => drainForSend(account, signal, {target}),
    afterSend: (account, signal, initial) => drainForSend(account, signal, {initial, automatic: true}),
    reset: (preserveUnlock = false) => setAccount(undefined, preserveUnlock)};
}
