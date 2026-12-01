import {apiRequest} from './api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {signTransferLocally} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateTransferTemplate} from './wallet-signing.mjs';

const SIGNING_TIMEOUT_MS = 60_000;
const signingMessages = {
  'sender-mismatch': 'The prepared transfer is from a different account. Reload your wallet and review a new transfer.',
  'recipient-mismatch': 'The prepared transfer has a different recipient. Check the recipient account ID and review a new transfer.',
  'amount-mismatch': 'The prepared amount does not match your review and displayed balance. Reload your wallet and review a new transfer.',
  'invalid-template': 'The wallet service returned transfer details that cannot be signed. Review a new transfer and try again.',
  'invalid-backup': 'Your encrypted wallet backup is unreadable. Reload your wallet. If the problem continues, contact support.',
  'unsupported-backup': 'This version of the wallet cannot open your encrypted backup. Reload to get the latest version.',
  'backup-unlock-failed': 'Could not unlock your wallet. Check your wallet passphrase and try again. If you are sure it is correct, the encrypted backup may be damaged.',
  'key-mismatch': 'The encrypted backup contains a key for a different account. Reload your wallet. If the problem continues, contact support.',
  'worker-unavailable': 'This browser could not start local signing. Reload the wallet or try another up-to-date browser.',
};

function signingMessage(code) {
  return typeof code === 'string' && Object.hasOwn(signingMessages, code)
    ? signingMessages[code]
    : 'Could not sign this transfer on this device. Try again or reload the wallet.';
}

const rateLimitMessage = 'There have been too many wallet requests. Wait a moment before trying again.';
const unfundedSenderMessage = 'Your sending account hasn’t received funds on this network yet. Fund it, then reload your wallet and try again.';

function prepareRequestMessage(error) {
  const message = error.message.trim();
  if ([400, 404].includes(error.status) && /\baccount (?:not found|could not be found|was not found)\.?$/i.test(message)) {
    if (/^get transfer (?:account info|balance):/i.test(message)) return unfundedSenderMessage;
    return 'The account for this transfer could not be found. Check the account IDs and try again.';
  }
  if (error.status === 400) {
    switch (message) {
      case 'the sending account has not received funds on this network': return unfundedSenderMessage;
      case 'invalid recipient account address': return 'That recipient account ID is not valid. Check it and try again.';
      case 'insufficient balance': return 'You don’t have enough funds for this amount. Enter a smaller amount in raw units.';
      case 'account does not belong to authenticated user': return 'This account no longer matches your session. Reload your wallet and try again.';
      // Preserve specific validation details we don't have a friendlier message for.
      default: return error.message;
    }
  }
  if (error.status === 429) return rateLimitMessage;
  if (error.status == null && error.name === 'APIError') {
    return 'Could not reach the wallet service. Check your connection and try again.';
  }
  return 'The wallet service could not prepare this transfer. Try again in a moment.';
}

function backupRequestMessage(status) {
  if (status === 429) return rateLimitMessage;
  if (status == null) return 'Could not reach the wallet service to load your encrypted backup. Check your connection and try again.';
  return 'The wallet service could not load your encrypted backup. Try again in a moment.';
}

export function createSendView(section) {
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
    fields.disabled = !accountId || Boolean(pending || intent);
    review.hidden = !intent;
    cancelButton.hidden = !pending && !intent;
    reviewRecipient.textContent = intent?.recipient ?? '';
    reviewAmount.textContent = intent?.amount ?? '';
    reviewExpiry.textContent = intent?.expiry ?? '';
    unlockForm.hidden = !intent || Boolean(intent.signature);
    unlockFields.disabled = Boolean(pending) || unlockForm.hidden;
  }

  function discard() {
    pending?.abort();
    pending = undefined;
    intent = undefined;
    clearTimeout(expiryTimer);
    passphraseInput.value = '';
    status.textContent = '';
    render();
  }

  function setAccount(id, rawBalance) {
    accountId = id;
    balance = rawBalance;
    form.reset();
    discard();
  }

  function expire() {
    discard();
    status.textContent = 'The prepared transfer expired. Review a new transfer to try again.';
    recipientInput.focus();
  }

  async function prepare(event) {
    event.preventDefault();
    if (!accountId || pending || intent) return;
    const draft = refreshValidation();
    if (!draft) {
      form.reportValidity();
      return;
    }
    const {recipient, amount} = draft;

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
        status.textContent = 'The wallet service returned incomplete transfer details. Review a new transfer to try again.';
        return;
      }
      if (expiry <= Date.now()) {
        status.textContent = 'The prepared transfer expired. Review a new transfer to try again.';
        return;
      }
      intent = {prepared, recipient, amount, expiry: new Date(expiry).toISOString(), deadline: expiry};
      expiryTimer = setTimeout(expire, Math.min(expiry - Date.now(), 2_147_483_647));
      status.textContent = 'Review the transfer details. No funds have been sent.';
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      status.textContent = prepareRequestMessage(error);
    } finally {
      if (pending === operation) {
        pending = undefined;
        render();
        if (intent) get('review-heading').focus();
      }
    }
  }

  async function signTransfer(event) {
    event.preventDefault();
    if (!intent || pending || intent.signature || !passphraseInput.value) return;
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
      status.textContent = 'Local signing requires HTTPS or localhost and a current browser.';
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
      status.textContent = 'Local signing timed out. Enter your passphrase to try again.';
      render();
      passphraseInput.focus();
    }, SIGNING_TIMEOUT_MS);
    signal.addEventListener('abort', () => {
      clearTimeout(timer);
      passphrase = '';
    }, {once: true});
    status.textContent = 'Unlocking and signing on this device…';
    render();
    try {
      const backup = await apiRequest(enrollmentPath, {signal});
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire();
      if (typeof backup?.account_id !== 'string') {
        status.textContent = 'The wallet service returned an unreadable backup response. Try again in a moment.';
        return;
      }
      if (backup.account_id !== details.accountId) {
        status.textContent = 'Your wallet account no longer matches this transfer. Reload your wallet and review a new transfer.';
        return;
      }
      if (backup.encrypted_key == null) {
        status.textContent = 'This account has no encrypted signing backup. It cannot sign transfers in this wallet.';
        return;
      }
      const signing = signTransferLocally({encryptedKey: backup.encrypted_key, passphrase, block, workRoot, review: details}, signal);
      passphrase = '';
      const signature = await signing;
      signal.throwIfAborted();
      if (Date.now() >= current.deadline) return expire();
      clearTimeout(timer);
      current.signature = signature;
      status.textContent = 'Generating transfer work on this device…';
      render();
      get('review-heading').focus();
      try {
        const work = await generateWorkLocally(workRoot, workThreshold, signal);
        signal.throwIfAborted();
        if (Date.now() >= current.deadline) return expire();
        current.work = work;
        status.textContent = 'Transfer signed and work generated locally. No funds were sent.';
      } catch {
        if (signal.aborted) return;
        if (Date.now() >= current.deadline) return expire();
        discard();
        status.textContent = 'Could not generate transfer work on this device. Review a new transfer to try again.';
        recipientInput.focus();
      }
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      status.textContent = error.name === 'APIError' ? backupRequestMessage(error.status) : signingMessage(error.code);
    } finally {
      clearTimeout(timer);
      passphrase = '';
      if (pending === operation) {
        pending = undefined;
        render();
        if (!current.signature) passphraseInput.focus();
      }
    }
  }

  function cancel() {
    discard();
    status.textContent = 'Transfer canceled. No funds were sent.';
    recipientInput.focus();
  }

  for (const event of ['input', 'change']) {
    form.addEventListener(event, () => {
      refreshValidation();
      if (!pending && !intent) status.textContent = '';
    });
  }
  form.addEventListener('reset', () => validate(recipientInput.defaultValue, amountInput.defaultValue));
  form.addEventListener('submit', prepare);
  unlockForm.addEventListener('submit', signTransfer);
  cancelButton.addEventListener('click', cancel);
  refreshValidation();
  return {setAccount, reset: () => setAccount(undefined)};
}
