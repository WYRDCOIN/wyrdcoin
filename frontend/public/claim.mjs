import {apiRequest} from './api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {signTransferLocally} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateClaimTemplate} from './wallet-signing.mjs';

export function createClaimView(section, {beginOperation = () => () => {}, refreshWallet} = {}) {
  const get = id => section.querySelector(`#claim-${id}`);
  const panel = get('review');
  const status = get('status');
  const input = get('passphrase');
  const fields = get('fields');
  const cancel = get('cancel');
  let accountId, balance, active;

  function discard(message = '', restoreFocus = false) {
    const previous = active;
    active = undefined;
    previous?.controller.abort();
    clearTimeout(previous?.expiryTimer);
    previous?.release();
    input.value = '';
    panel.hidden = true;
    cancel.hidden = true;
    status.textContent = message;
    if (restoreFocus) {
      if (previous?.trigger?.isConnected) previous.trigger.focus();
      else status.focus();
    }
  }

  function setAccount(id, rawBalance) {
    discard();
    accountId = id;
    balance = rawBalance;
  }

  async function prepare({reference, amount}, trigger) {
    if (!accountId || active) return;
    const release = beginOperation();
    if (!release) return;
    const controller = new AbortController();
    const {signal} = controller;
    const current = active = {controller, trigger, release};
    status.textContent = 'Preparing claim…';
    cancel.hidden = false;
    try {
      const prepared = await apiRequest(`/wallet/${encodeURIComponent(accountId)}/claim/prepare`, {
        method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({reference}), signal,
      });
      signal.throwIfAborted();
      const deadline = typeof prepared?.expires_at === 'string' ? Date.parse(prepared.expires_at) : NaN;
      if (!prepared?.claim_id || typeof prepared.claim_id !== 'string' || !Number.isFinite(deadline) ||
          prepared.amount !== amount || !isWorkThreshold(prepared.work_threshold)) {
        throw new Error('Unexpected claim intent.');
      }
      const review = {accountId, reference, amount, balance, previous: prepared.previous, representative: prepared.representative};
      validateClaimTemplate(prepared.block, prepared.work_root, review);
      if (deadline <= Date.now()) return expire(current);
      Object.assign(current, {prepared, review, deadline});
      current.expiryTimer = setTimeout(() => expire(current),
        Math.min(deadline - Date.now(), 2_147_483_647));
      get('reference').textContent = reference;
      get('amount').textContent = amount;
      get('expiry').textContent = new Date(deadline).toISOString();
      status.textContent = '';
      fields.disabled = false;
      panel.hidden = false;
      get('heading').focus();
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      if (error.status === 409) return reconcile(current, 'Incoming transfer is no longer available.');
      discard('Couldn’t prepare the claim. Reload your wallet and try again.', true);
    }
  }

  function expire(current) {
    current.controller.abort();
    current.controller = new AbortController();
    return reconcile(current, 'Claim expired. Review a new one.');
  }

  async function reconcile(current, message, checkHistory = false) {
    clearTimeout(current.expiryTimer);
    current.publishing = true;
    input.value = '';
    panel.hidden = true;
    cancel.hidden = true;
    status.textContent = `${message} Refreshing wallet…`;
    status.focus();
    const {signal} = current.controller;
    try {
      const updatedBalance = await refreshWallet(accountId, signal, checkHistory);
      signal.throwIfAborted();
      balance = updatedBalance;
      discard(checkHistory ? `${message} Check the refreshed balance, incoming funds, and transaction history before trying again.` : message);
    } catch {
      if (signal.aborted) return;
      // Keep both write flows blocked rather than using a stale wallet snapshot.
      status.textContent = `${message} Couldn’t refresh. Reload your wallet${checkHistory ? ' and check transaction history' : ''} before trying again.`;
    }
  }

  async function publish(current, signature, work) {
    clearTimeout(current.expiryTimer);
    current.publishing = true;
    panel.hidden = true;
    cancel.hidden = true;
    status.textContent = 'Publishing claim…';
    status.focus();
    const {signal} = current.controller;
    let result;
    try {
      result = await apiRequest(`/wallet/${encodeURIComponent(accountId)}/claim`, {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({claim_id: current.prepared.claim_id, signature, work}),
        signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]),
      });
      signal.throwIfAborted();
      if (typeof result?.hash !== 'string' || !/^[a-f\d]{64}$/i.test(result.hash)) throw new Error('Invalid claim response.');
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      if (error.status === 409 || error.status === 404) return reconcile(current, 'Claim expired or wallet changed.');
      if (error.status === 400) return discard('Claim rejected. Review a new one.', true);
      if (error.status === 429) return discard('Too many requests. Try again shortly.', true);
      return reconcile(current, 'Claim status unknown.', true);
    }
    return reconcile(current, `Claim accepted for processing. Reference: ${result.hash}. Check transaction history for confirmation.`);
  }

  async function sign(event) {
    event.preventDefault();
    const current = active;
    if (!current?.prepared || current.signing || current.publishing || !input.value) return;
    if (Date.now() >= current.deadline) return expire(current);
    if (!globalThis.isSecureContext || typeof Worker !== 'function') {
      input.value = '';
      status.textContent = 'Use HTTPS or localhost and a current browser to sign claims.';
      return;
    }
    const {signal} = current.controller;
    const {prepared, review} = current;
    const timer = setTimeout(() => discard('Unlock timed out. Review the claim again.', true), 60_000);
    let passphrase = input.value;
    const clearUnlock = () => {
      clearTimeout(timer);
      passphrase = '';
    };
    signal.addEventListener('abort', clearUnlock, {once: true});
    input.value = '';
    current.signing = true;
    fields.disabled = true;
    status.textContent = 'Unlocking wallet…';
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire(current);
      if (backup?.account_id !== review.accountId || backup.encrypted_key == null) {
        return discard('No matching wallet backup. Claim signing is unavailable.', true);
      }
      const signing = signTransferLocally({operation: 'claim', encryptedKey: backup.encrypted_key,
        passphrase, block: prepared.block, workRoot: prepared.work_root, review}, signal);
      passphrase = '';
      const signature = await signing;
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire(current);
      clearUnlock();
      status.textContent = 'Generating claim work…';
      const work = await generateWorkLocally(prepared.work_root, prepared.work_threshold, signal);
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire(current);
      await publish(current, signature, work);
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      if (error.code === 'backup-unlock-failed') {
        status.textContent = 'Couldn’t unlock wallet. Check your passphrase.';
        current.signing = false;
        fields.disabled = false;
        input.focus();
      } else {
        discard('Couldn’t sign or generate work. Review the claim again.', true);
      }
    } finally {
      clearUnlock();
      signal.removeEventListener('abort', clearUnlock);
    }
  }

  get('unlock').addEventListener('submit', sign);
  cancel.addEventListener('click', () => {
    if (active && !active.publishing) discard('Claim canceled.', true);
  });
  return {setAccount, prepare, reset: () => setAccount()};
}
