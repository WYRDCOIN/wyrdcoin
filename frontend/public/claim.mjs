import {apiRequest} from './api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {signTransferLocally} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateClaimTemplate} from './wallet-signing.mjs';

export function createClaimView(section) {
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
    input.value = '';
    panel.hidden = true;
    cancel.hidden = true;
    status.textContent = message;
    if (restoreFocus) previous?.trigger?.focus();
  }

  function setAccount(id, rawBalance) {
    discard();
    accountId = id;
    balance = rawBalance;
  }

  async function prepare({reference, amount}, trigger) {
    if (!accountId || active) return;
    const controller = new AbortController();
    const {signal} = controller;
    const current = active = {controller, trigger};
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
      if (deadline <= Date.now()) return discard('Claim expired. Review a new one.', true);
      Object.assign(current, {prepared, review, deadline});
      current.expiryTimer = setTimeout(() => discard('Claim expired. Review a new one.', true),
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
      discard(error.status === 409 ? 'Incoming transfer is no longer available. Reload your wallet.' :
        'Couldn’t prepare the claim. Reload your wallet and try again.', true);
    }
  }

  async function sign(event) {
    event.preventDefault();
    const current = active;
    if (!current?.prepared || current.signing || !input.value) return;
    if (Date.now() >= current.deadline) return discard('Claim expired. Review a new one.', true);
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
      if (Date.now() >= current.deadline) return discard('Claim expired. Review a new one.', true);
      if (backup?.account_id !== review.accountId || backup.encrypted_key == null) {
        return discard('No matching wallet backup. Claim signing is unavailable.', true);
      }
      const signature = signTransferLocally({operation: 'claim', encryptedKey: backup.encrypted_key,
        passphrase, block: prepared.block, workRoot: prepared.work_root, review}, signal);
      passphrase = '';
      await signature;
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return discard('Claim expired. Review a new one.', true);
      clearUnlock();
      status.textContent = 'Generating claim work…';
      await generateWorkLocally(prepared.work_root, prepared.work_threshold, signal);
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return discard('Claim expired. Review a new one.', true);
      // Publishing is deliberately not implemented yet. Discard both results.
      discard('Claim signed and work generated locally. Nothing was published.', true);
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
  cancel.addEventListener('click', () => discard('Claim canceled.', true));
  return {setAccount, prepare, reset: () => setAccount()};
}
