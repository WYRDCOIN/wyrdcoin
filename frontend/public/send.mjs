import {apiRequest} from './api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {signTransferLocally} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateTransferTemplate} from './wallet-signing.mjs';

const SIGNING_TIMEOUT_MS = 60_000;
const SUBMIT_TIMEOUT_MS = 30_000;
const signingMessages = {
  'sender-mismatch': 'The sender changed. Reload your wallet and review again.',
  'recipient-mismatch': 'The recipient changed. Check the account ID and review again.',
  'amount-mismatch': 'The amounts don’t match. Reload your wallet and review again.',
  'invalid-template': 'Couldn’t verify transfer details. Review a new transfer.',
  'invalid-backup': 'Wallet backup is unreadable. Reload or contact support.',
  'unsupported-backup': 'Reload to get the latest wallet version.',
  'backup-unlock-failed': 'Couldn’t unlock wallet. Check your passphrase.',
  'key-mismatch': 'Backup belongs to another account. Reload or contact support.',
  'worker-unavailable': 'Couldn’t unlock wallet. Reload or try another browser.',
};

function signingMessage(code) {
  return typeof code === 'string' && Object.hasOwn(signingMessages, code)
    ? signingMessages[code]
    : 'Couldn’t unlock wallet. Try again or reload.';
}

const rateLimitMessage = 'Too many requests. Try again shortly.';
const unfundedSenderMessage = 'This wallet has no funds yet.';
const expiredMessage = 'Transfer expired. Review a new one.';
const prepareFailureMessage = 'Couldn’t prepare transfer. Try again.';

function prepareRequestMessage(error) {
  const message = error.message.trim();
  if ([400, 404].includes(error.status) && /\baccount (?:not found|could not be found|was not found)\.?$/i.test(message)) {
    if (/^get transfer (?:account info|balance):/i.test(message)) return unfundedSenderMessage;
    return 'Account not found. Check the account IDs.';
  }
  if (error.status === 400) {
    if (/^invalid recipient\b/i.test(message)) return 'Invalid recipient account ID.';
    if (/^amount must be\b/i.test(message)) return 'Enter a positive whole-number amount in raw units.';
    if (message === 'the sending account has not received funds on this network') return unfundedSenderMessage;
    if (message === 'insufficient balance') return 'Not enough funds. Enter a smaller amount.';
    if (message === 'account does not belong to authenticated user') return 'Account changed. Reload your wallet.';
  }
  if (error.status === 429) return rateLimitMessage;
  if (error.status == null && error.name === 'APIError') return 'Couldn’t connect. Check your connection.';
  return prepareFailureMessage;
}

function backupRequestMessage(status) {
  if (status === 429) return rateLimitMessage;
  if (status == null) return 'Couldn’t connect. Check your connection.';
  return 'Couldn’t load wallet backup. Try again.';
}

export function createSendView(section, {refreshBalance, beginOperation = () => () => {}} = {}) {
  const get = id => section.querySelector(`#send-${id}`);
  const form = get('form');
  const fields = get('fields');
  const recipientInput = get('recipient');
  const amountInput = get('amount');
  const recipientFeedback = get('recipient-feedback');
  const amountFeedback = get('amount-feedback');
  const status = get('status');
  const review = get('review');
  const reviewRecipient = get('review-recipient');
  const reviewAmount = get('review-amount');
  const reviewExpiry = get('review-expiry');
  const cancelButton = get('cancel');
  const unlockForm = get('unlock-form');
  const unlockFields = get('unlock-fields');
  const passphraseInput = get('passphrase');
  let accountId, balance, pending, intent, expiryTimer;
  let submitting = false;
  let needsReload = false;
  let releaseOperation;

  function release() {
    releaseOperation?.();
    releaseOperation = undefined;
  }

  function showFeedback(feedback, message, valid) {
    if (feedback.textContent !== message) feedback.textContent = message;
    feedback.dataset.valid = String(valid);
  }

  function validate(recipientValue, amountValue) {
    const recipient = recipientValue.trim();
    const amount = amountValue.trim();
    const recipientEntered = recipient !== '';
    const amountValid = /^\d+$/.test(amount) && /[1-9]/.test(amount);
    const recipientHint = 'Enter a recipient account ID.';
    const amountHint = 'Enter a positive whole-number amount in raw units.';
    recipientInput.setCustomValidity(recipientValue && !recipientEntered ? recipientHint : '');
    amountInput.setCustomValidity(amountValue && !amountValid ? amountHint : '');
    // The server checks whether the recipient is valid and whether funds are available.
    showFeedback(recipientFeedback, recipientEntered ? 'Recipient entered.' : recipientHint, recipientEntered);
    showFeedback(amountFeedback, amountValid ? 'Amount format is valid.' : amountHint, amountValid);
    return recipientEntered && amountValid ? {recipient, amount} : null;
  }

  function refreshValidation() {
    return validate(recipientInput.value, amountInput.value);
  }

  function render() {
    form.hidden = Boolean(intent);
    fields.disabled = !accountId || needsReload || Boolean(pending || intent);
    review.hidden = !intent;
    cancelButton.hidden = submitting || (!pending && !intent);
    reviewRecipient.textContent = intent?.recipient ?? '';
    reviewAmount.textContent = intent?.amount ?? '';
    reviewExpiry.textContent = intent?.expiry ?? '';
    unlockForm.hidden = !intent || Boolean(intent.signed);
    unlockFields.disabled = Boolean(pending) || unlockForm.hidden;
  }

  function discard() {
    pending?.abort();
    pending = undefined;
    intent = undefined;
    submitting = false;
    clearTimeout(expiryTimer);
    release();
    passphraseInput.value = '';
    status.textContent = '';
    render();
  }

  function setAccount(id, rawBalance) {
    accountId = id;
    balance = rawBalance;
    needsReload = false;
    form.reset();
    discard();
  }

  function expire() {
    discard();
    status.textContent = expiredMessage;
    recipientInput.focus();
  }

  async function prepare(event) {
    event.preventDefault();
    if (!accountId || needsReload || pending || intent) return;
    const draft = refreshValidation();
    if (!draft) {
      form.reportValidity();
      return;
    }
    const {recipient, amount} = draft;
    releaseOperation = beginOperation();
    if (!releaseOperation) return;

    const operation = new AbortController();
    pending = operation;
    const {signal} = operation;
    status.textContent = 'Preparing transfer…';
    render();
    try {
      const prepared = await apiRequest(`/wallet/${encodeURIComponent(accountId)}/transfer/prepare`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({recipient, amount}),
        signal,
      });
      signal.throwIfAborted();
      const expiry = typeof prepared?.expires_at === 'string' ? Date.parse(prepared.expires_at) : NaN;
      if (typeof prepared?.transfer_id !== 'string' || !prepared.transfer_id || !Number.isFinite(expiry) || !isWorkThreshold(prepared.work_threshold)) {
        status.textContent = prepareFailureMessage;
        return;
      }
      if (expiry <= Date.now()) {
        status.textContent = expiredMessage;
        return;
      }
      intent = {prepared, recipient, amount, expiry: new Date(expiry).toISOString(), deadline: expiry};
      expiryTimer = setTimeout(expire, Math.min(expiry - Date.now(), 2_147_483_647));
      status.textContent = '';
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      status.textContent = prepareRequestMessage(error);
    } finally {
      if (pending === operation) {
        pending = undefined;
        render();
        if (intent) get('review-heading').focus();
        else release();
      }
    }
  }

  async function signTransfer(event) {
    event.preventDefault();
    if (!intent || pending || intent.signed || !passphraseInput.value) return;
    if (Date.now() >= intent.deadline) return expire();

    const current = intent;
    const {block, work_root: workRoot, work_threshold: workThreshold} = current.prepared;
    const details = {accountId, recipient: current.recipient, amount: current.amount, balance};
    try {
      validateTransferTemplate(block, workRoot, details);
    } catch (error) {
      discard();
      status.textContent = signingMessage(error.code);
      recipientInput.focus();
      return;
    }
    if (!globalThis.isSecureContext || typeof Worker !== 'function') {
      passphraseInput.value = '';
      status.textContent = 'Use HTTPS or localhost and a current browser to send.';
      return;
    }

    let passphrase = passphraseInput.value;
    passphraseInput.value = '';
    const operation = new AbortController();
    const {signal} = operation;
    pending = operation;
    const timer = setTimeout(() => {
      operation.abort();
      if (pending !== operation) return;
      pending = undefined;
      if (Date.now() >= current.deadline) return expire();
      status.textContent = 'Unlock timed out. Enter your passphrase again.';
      render();
      passphraseInput.focus();
    }, SIGNING_TIMEOUT_MS);
    signal.addEventListener('abort', () => {
      clearTimeout(timer);
      passphrase = '';
    }, {once: true});
    status.textContent = 'Unlocking wallet…';
    render();
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire();
      if (typeof backup?.account_id !== 'string') {
        status.textContent = 'Couldn’t load wallet backup. Try again.';
        return;
      }
      if (backup.account_id !== details.accountId) {
        status.textContent = 'Account changed. Reload your wallet and review again.';
        return;
      }
      if (backup.encrypted_key == null) {
        status.textContent = 'No wallet backup. Sending is unavailable.';
        return;
      }
      const signing = signTransferLocally({encryptedKey: backup.encrypted_key, passphrase, block, workRoot, review: details}, signal);
      passphrase = '';
      const signature = await signing;
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire();
      clearTimeout(timer);
      current.signed = true;
      status.textContent = 'Getting transfer ready…';
      render();
      get('review-heading').focus();
      let work;
      try {
        work = await generateWorkLocally(workRoot, workThreshold, signal);
        signal.throwIfAborted();
      } catch {
        if (signal.aborted) return;
        if (Date.now() >= current.deadline) return expire();
        discard();
        status.textContent = 'Couldn’t get transfer ready. Review a new one.';
        recipientInput.focus();
        return;
      }
      if (Date.now() >= current.deadline) return expire();
      await submitTransfer(details.accountId, current.prepared.transfer_id, signature, work, signal);
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      status.textContent = error.name === 'APIError' ? backupRequestMessage(error.status) : signingMessage(error.code);
    } finally {
      clearTimeout(timer);
      passphrase = '';
      if (pending === operation) {
        pending = undefined;
        render();
        if (!current.signed) passphraseInput.focus();
      }
    }
  }

  async function submitTransfer(sender, transferID, signature, work, signal) {
    // Once the POST starts, expiry and cancellation must not imply it was undone.
    clearTimeout(expiryTimer);
    submitting = true;
    status.textContent = 'Sending…';
    render();
    status.focus();
    try {
      const result = await apiRequest(`/wallet/${encodeURIComponent(sender)}/transfer`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({transfer_id: transferID, signature, work}),
        signal: AbortSignal.any([signal, AbortSignal.timeout(SUBMIT_TIMEOUT_MS)]),
      });
      signal.throwIfAborted();
      if (typeof result?.hash !== 'string' || !/^[a-f\d]{64}$/i.test(result.hash)) {
        throw new Error('Invalid transfer response.');
      }
      const accepted = `Transfer accepted. Reference: ${result.hash}.`;
      form.reset();
      status.textContent = `${accepted} Refreshing balance…`;
      try {
        const updated = await refreshBalance(sender, signal);
        signal.throwIfAborted();
        balance = updated;
        status.textContent = accepted;
      } catch {
        if (signal.aborted) return;
        needsReload = true;
        status.textContent = `${accepted} Reload your wallet to update the balance.`;
      }
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      if (error.status === 409) {
        status.textContent = 'Transfer expired or is no longer valid. Review a new one.';
      } else if (error.status === 400 && /transfer intent is stale/i.test(error.message)) {
        needsReload = true;
        status.textContent = 'Wallet changed. Reload and review a new transfer.';
      } else if (error.status === 429) {
        status.textContent = rateLimitMessage;
      } else if (error.status === 400) {
        status.textContent = 'Transfer rejected. Review a new one.';
      } else {
        needsReload = true;
        status.textContent = 'Transfer status unknown. Reload and check your balance and transaction history before sending again.';
      }
    } finally {
      if (!signal.aborted) {
        submitting = false;
        intent = undefined;
        if (!needsReload) release();
      }
    }
  }

  function cancel() {
    if (submitting || (!pending && !intent)) return;
    discard();
    status.textContent = 'Transfer canceled.';
    recipientInput.focus();
  }

  for (const event of ['input', 'change']) {
    form.addEventListener(event, () => {
      refreshValidation();
      if (!pending && !intent && !needsReload) status.textContent = '';
    });
  }
  form.addEventListener('reset', () => validate(recipientInput.defaultValue, amountInput.defaultValue));
  form.addEventListener('submit', prepare);
  unlockForm.addEventListener('submit', signTransfer);
  cancelButton.addEventListener('click', cancel);
  refreshValidation();
  return {setAccount, updateBalance: rawBalance => { balance = rawBalance; }, reset: () => setAccount(undefined)};
}
