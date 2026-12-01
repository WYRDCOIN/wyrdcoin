import {apiRequest} from './api.mjs';
import {claimOutcomeUnknown, prepareClaim, publishClaim} from './claim-api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {fetchIncomingPage, readWalletFunds} from './incoming.mjs';
import {createClaimSigner} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';

const unlockMs = 60_000;
const pollMs = 15_000;

export function createClaimQueue({status, stop, beginOperation, refreshWallet}) {
  let accountId, enabled, session, active, poll;

  function render() {
    stop.hidden = !active || !session;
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
    if (!enabled && session) lock('Automatic claiming stopped. A claim already sent may still complete.');
  }

  function canClaim() {
    return Boolean(enabled && accountId && !active);
  }

  function begin() {
    if (!canClaim()) return;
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
      if (operation) void drain(operation, session, undefined, true);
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
    if (session === unlocked && Date.now() >= unlocked.deadline) lock('Wallet locked: unlock timed out.');
    unlocked.controller.signal.throwIfAborted();
  }

  async function drain(operation, unlocked, first, automatic = false) {
    const {accountId, controller: {signal}} = operation;
    const local = AbortSignal.any([signal, unlocked.controller.signal]);
    let accepted = 0, previous, publishing = false, unknown = false, summary;
    try {
      checkUnlocked(unlocked);
      let balance = first?.review.balance;
      if (!first) {
        const wallet = await apiRequest('/wallet', {signal: local});
        local.throwIfAborted();
        ({balance} = readWalletFunds(wallet?.accounts?.[0], accountId));
      }
      for (;;) {
        checkUnlocked(unlocked);
        let claim = first;
        first = undefined;
        if (!claim) {
          const {incoming} = await fetchIncomingPage(accountId, '', local);
          if (incoming.length === 0) {
            if (automatic && !accepted) return finish(operation);
            break;
          }
          checkUnlocked(unlocked);
          status.textContent = `Claims accepted: ${accepted}. Preparing the next claim…`;
          claim = await prepareClaim(accountId, balance, incoming[0], local, previous);
        }
        const {prepared, review, deadline} = claim;
        checkUnlocked(unlocked);
        if (Date.now() >= deadline) throw new Error('Claim expired.');
        const claimSignal = AbortSignal.any([local, AbortSignal.timeout(Math.max(0, Math.min(deadline - Date.now(), 2_147_483_647)))]);
        const signature = await unlocked.signer.sign(prepared.block, prepared.work_root, review);
        claimSignal.throwIfAborted();
        status.textContent = `Claims accepted: ${accepted}. Generating claim work…`;
        const work = await generateWorkLocally(prepared.work_root, prepared.work_threshold, claimSignal);
        checkUnlocked(unlocked);
        claimSignal.throwIfAborted();
        if (Date.now() >= deadline) throw new Error('Claim expired.');
        publishing = true;
        status.textContent = `Claims accepted: ${accepted}. Publishing the next claim…`;
        // Cancel local work, not a POST already sent. Reconcile its result first.
        previous = await publishClaim(accountId, prepared.claim_id, signature, work, signal);
        publishing = false;
        accepted++;
        // The dashboard is confirmed-only; build on our last accepted frontier.
        balance = prepared.block.balance;
      }
      summary = accepted ? `Claims accepted: ${accepted}. Check transaction history for confirmation.` : 'No confirmed incoming transfers to claim.';
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      unknown = publishing && claimOutcomeUnknown(error);
      const reason = unknown ? 'The last claim’s status is unknown.' : local.aborted ? 'Claiming stopped; the wallet is locked.' :
        'Couldn’t continue claiming. Review incoming funds before trying again.';
      summary = `Claims accepted: ${accepted}. ${reason}`;
      lock();
    }
    if (signal.aborted) return;
    status.textContent = `${summary} Refreshing wallet…`;
    try {
      await refreshWallet(accountId, signal, unknown);
      signal.throwIfAborted();
      status.textContent = unknown ? `${summary} Check the refreshed balance, incoming funds, and history before trying again.` : summary;
      finish(operation);
    } catch {
      if (signal.aborted) return;
      lock(`${summary} Couldn’t refresh. Reload the wallet and check history before trying again.`);
      // Keep writes blocked until the page reloads with an up-to-date snapshot.
    }
  }

  async function authorize(first, passphrase) {
    const operation = begin();
    if (!operation) return;
    lock();
    const unlocked = session = {controller: new AbortController()};
    const {signal} = unlocked.controller;
    const clearPassphrase = () => { passphrase = ''; };
    signal.addEventListener('abort', clearPassphrase, {once: true});
    armTimeout(unlocked, 'Unlock timed out. Review the claim again.');
    status.textContent = 'Unlocking wallet…';
    render();
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      checkUnlocked(unlocked);
      if (backup?.account_id !== operation.accountId || backup.encrypted_key == null) {
        lock('No matching wallet backup. Claim signing is unavailable.');
        return finish(operation);
      }
      const signer = createClaimSigner(signal);
      const opening = signer.unlock(operation.accountId, backup.encrypted_key, passphrase);
      clearPassphrase();
      await opening;
      checkUnlocked(unlocked);
      Object.assign(unlocked, {signer, ready: true});
      armTimeout(unlocked, 'Wallet locked: unlock timed out.');
    } catch (error) {
      if (!signal.aborted && error.status !== 401) {
        lock(error.code === 'backup-unlock-failed' ? 'Couldn’t unlock wallet. Check your passphrase and review the claim again.' : 'Couldn’t unlock wallet. Review the claim again.');
      }
      return finish(operation);
    } finally {
      clearPassphrase();
      signal.removeEventListener('abort', clearPassphrase);
    }
    return drain(operation, unlocked, first);
  }

  stop.addEventListener('click', () => lock('Claiming stopped. A claim already sent may still complete.'));
  setAccount();
  return {setAccount, setEnabled, canClaim, authorize, reset: () => setAccount()};
}
