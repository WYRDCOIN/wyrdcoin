import {copy} from './copy.mjs';
import {apiRequest} from './api.mjs';
import {enrollmentPath} from './enrollment-client.mjs';
import {signTransferLocally} from './transfer-signing-client.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateRecipient, validateTransferTemplate} from './wallet-signing.mjs';
import {parseWyrd} from './amount.mjs';

const SIGNING_TIMEOUT_MS = 60_000;
const SUBMIT_TIMEOUT_MS = 30_000;
const signingMessages = {
  'sender-mismatch': copy.senderMismatch,
  'recipient-mismatch': copy.recipientMismatch,
  'amount-mismatch': copy.amountMismatch,
  'invalid-template': copy.invalidTransferTemplate,
  'invalid-backup': copy.invalidBackup,
  'unsupported-backup': copy.unsupportedBackup,
  'backup-unlock-failed': copy.wrongPassphrase,
  'key-mismatch': copy.backupAccountMismatch,
  'worker-unavailable': copy.signingWorkerUnavailable,
};

function signingMessage(code) {
  return typeof code === 'string' && Object.hasOwn(signingMessages, code)
    ? signingMessages[code]
    : copy.unlockFailed;
}

const rateLimitMessage = copy.rateLimited;
const unfundedSenderMessage = copy.unfundedSender;
const expiredMessage = copy.transferExpired;
const prepareFailureMessage = copy.transferPrepareFailed;

function draftAmountRaw(value) {
  return parseWyrd(value) ?? value;
}

function prepareRequestMessage(error) {
  const message = error.message.trim();
  if ([400, 404].includes(error.status) && /\baccount (?:not found|could not be found|was not found)\.?$/i.test(message)) {
    if (/^get transfer (?:account info|balance):/i.test(message)) return unfundedSenderMessage;
    return copy.accountNotFound;
  }
  if (error.status === 400) {
    if (/^invalid recipient\b/i.test(message)) return copy.invalidRecipientAccountId;
    if (/^amount must be\b/i.test(message)) return copy.amountHint;
    if (message === 'the sending account has not received funds on this network') return unfundedSenderMessage;
    if (message === 'insufficient balance') return copy.insufficientFunds;
    if (message === 'account does not belong to authenticated user') return copy.accountChanged;
  }
  if (error.status === 429) return rateLimitMessage;
  if (error.status == null && error.name === 'APIError') return copy.connectionFailed;
  return prepareFailureMessage;
}

function backupRequestMessage(status) {
  if (status === 429) return rateLimitMessage;
  if (status == null) return copy.connectionFailed;
  return copy.backupReadFailed;
}

export function createSendView(section, {refreshBalance, claimQueue, requestPassphrase, requestConfirmation,
  beginOperation = () => () => {}} = {}) {
  const get = id => section.querySelector(`#send-${id}`);
  const form = get('form');
  const fields = get('fields');
  const recipientInput = get('recipient');
  const amountInput = get('amount');
  const recipientFeedback = get('recipient-feedback');
  const amountFeedback = get('amount-feedback');
  const status = get('status');
  const cancelButton = get('cancel');
  let accountId, balance, incoming, pending, expiryTimer, unlocked;
  let funding = false;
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
    const amount = parseWyrd(amountValue);
    const recipientEntered = recipient !== '';
    const amountValid = amount !== null;
    const recipientHint = copy.recipientHint;
    const amountHint = copy.amountHint;
    recipientInput.setCustomValidity(recipientValue && !recipientEntered ? recipientHint : '');
    amountInput.setCustomValidity(amountValue && !amountValid ? amountHint : '');
    // The server checks whether the recipient is valid and whether funds are available.
    showFeedback(recipientFeedback, recipientEntered ? copy.recipientEntered : recipientHint, recipientEntered);
    showFeedback(amountFeedback, amountValid ? copy.amountValid : amountHint, amountValid);
    return recipientEntered && amountValid ? {recipient, amount: amountValue.trim()} : null;
  }

  function refreshValidation() {
    return validate(recipientInput.value, amountInput.value);
  }

  function render() {
    fields.disabled = !accountId || needsReload || Boolean(pending);
    cancelButton.hidden = submitting || !pending;
  }

  function lock() {
    const previous = unlocked;
    unlocked = undefined;
    previous?.lock();
  }

  function discard() {
    activeSendRequestId = undefined;
    lock();
    funding = false;
    pending?.abort();
    pending = undefined;
    submitting = false;
    clearTimeout(expiryTimer);
    release();
    status.textContent = '';
    render();
  }

  function updateBalance(rawBalance, rawIncoming) {
    balance = rawBalance;
    incoming = rawIncoming;
  }

  function setAccount(id, rawBalance, rawIncoming) {
    accountId = id;
    updateBalance(rawBalance, rawIncoming);
    needsReload = false;
    form.reset();
    discard();
  }

  function expire() {
    discard();
    status.textContent = expiredMessage;
    recipientInput.focus();
  }

  async function readBackup(sender, signal) {
    let backup;
    try {
      backup = await apiRequest(enrollmentPath, {signal});
      signal.throwIfAborted();
    } catch (error) {
      if (!signal.aborted && error.status !== 401) status.textContent = backupRequestMessage(error.status);
      return;
    }
    if (typeof backup?.account_id !== 'string') status.textContent = copy.backupReadFailed;
    else if (backup.account_id !== sender) status.textContent = copy.senderAccountChanged;
    else if (backup.encrypted_key == null) status.textContent = copy.sendBackupMissing;
    else return backup.encrypted_key;
  }

  async function send(event) {
    event.preventDefault();
    if (!accountId || needsReload || pending) return;
    const draft = refreshValidation();
    if (!draft) {
      form.reportValidity();
      return;
    }
    const {recipient, amount} = draft;
    const amountRaw = draftAmountRaw(amount);
    if (incoming != null && BigInt(amountRaw) > BigInt(balance) + BigInt(incoming)) {
      status.textContent = copy.insufficientFunds;
      return;
    }
    releaseOperation = beginOperation();
    if (!releaseOperation) return;
    const shortfall = claimQueue && incoming != null && BigInt(amountRaw) > BigInt(balance);
    if (shortfall) {
      try {
        validateRecipient(recipient);
      } catch {
        release();
        status.textContent = copy.invalidRecipientAccountId;
        return;
      }
    }

    const operation = new AbortController();
    const {signal} = operation;
    const sender = accountId;
    pending = operation;
    let passphrase, timer, transfer, signing, canceledPrompt;
    signal.addEventListener('abort', () => {
      clearTimeout(timer);
      passphrase = '';
    }, {once: true});
    status.textContent = '';
    render();
    try {
      if (!shortfall) {
        transfer = await prepareDraft(sender, draft, signal);
        signal.throwIfAborted();
        if (!transfer) return;
      }
      if (!globalThis.isSecureContext || typeof Worker !== 'function') {
        status.textContent = copy.sendBrowserRequired;
        return;
      }

      status.textContent = '';
      // Review the exact draft and any funding step, but only ask for a passphrase when locked.
      const borrowed = claimQueue?.borrowForSend(sender);
      const action = shortfall ? copy.acceptAndSend : copy.confirmAndSend;
      let confirmed;
      if (borrowed) {
        const reviewSignal = AbortSignal.any([signal, borrowed.signal]);
        confirmed = await requestConfirmation({title: action,
          description: shortfall ? copy.fundingSendDescription(amount, recipient) : copy.sendReviewDescription(amount, recipient),
          action}, reviewSignal);
        signal.throwIfAborted();
        if (borrowed.signal.aborted) {
          status.textContent = copy.walletLocked;
          return;
        }
      } else {
        passphrase = await requestPassphrase({title: copy.unlockWallet,
          description: shortfall ? copy.fundingUnlockDescription(amount, recipient) : copy.sendUnlockDescription(amount, recipient),
          action}, signal);
        confirmed = Boolean(passphrase);
      }
      signal.throwIfAborted();
      if (!confirmed) {
        canceledPrompt = true;
        status.textContent = copy.transferCanceled;
        return;
      }
      if (transfer && Date.now() >= transfer.deadline) return expire();
      if (borrowed) {
        unlocked = borrowed;
      } else {
        timer = setTimeout(() => {
          discard();
          status.textContent = copy.sendUnlockTimedOut;
          recipientInput.focus();
        }, SIGNING_TIMEOUT_MS);
        status.textContent = copy.unlockingWallet;
        const encryptedKey = await readBackup(sender, signal);
        signal.throwIfAborted();
        if (transfer && Date.now() >= transfer.deadline) return expire();
        if (encryptedKey == null) return;
        if (claimQueue) {
          const opening = claimQueue.unlockForSend(sender, encryptedKey, passphrase, signal);
          passphrase = '';
          const opened = await opening;
          if (signal.aborted) return opened.lock();
          unlocked = opened;
        } else {
          const {prepared, details} = transfer;
          signing = signTransferLocally({encryptedKey, passphrase,
            block: prepared.block, workRoot: prepared.work_root, review: details}, signal);
          passphrase = '';
        }
      }
      const local = unlocked ? AbortSignal.any([signal, unlocked.signal]) : signal;
      local.throwIfAborted();
      if (shortfall) {
        clearTimeout(timer);
        transfer = await fundTransfer(sender, draft, signal, local);
        signal.throwIfAborted();
        if (!transfer) return;
        funding = false;
        local.throwIfAborted();
      }
      const {prepared, details, deadline} = transfer;
      const {block, work_root: root, work_threshold: threshold} = prepared;
      const signature = await (signing ?? unlocked.signer.signTransfer(block, root, details));
      local.throwIfAborted();
      if (Date.now() >= deadline) return expire();
      clearTimeout(timer);
      status.textContent = copy.gettingTransferReady;
      status.focus();
      let work;
      try {
        work = await generateWorkLocally(root, threshold, local);
        local.throwIfAborted();
      } catch {
        if (signal.aborted) return;
        if (Date.now() >= deadline) return expire();
        status.textContent = copy.transferWorkFailed;
        return;
      }
      if (Date.now() >= deadline) return expire();
      await submitTransfer(sender, prepared, signature, work, signal, activeSendRequestId);
    } catch (error) {
      if (!signal.aborted && error.status !== 401) {
        status.textContent = funding ? copy.fundingStopped : signingMessage(error.code);
      }
    } finally {
      clearTimeout(timer);
      passphrase = '';
      if (pending === operation) {
        clearTimeout(expiryTimer);
        pending = undefined;
        funding = submitting = false;
        lock();
        if (!needsReload) release();
        render();
        if (canceledPrompt) recipientInput.focus();
      }
    }
  }

  async function prepareDraft(sender, {recipient, amount}, signal, previous) {
    status.textContent = copy.preparingTransfer;
    try {
      const prepared = await apiRequest(`/wallet/${encodeURIComponent(sender)}/transfer/prepare`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({recipient, amount: draftAmountRaw(amount)}),
        signal,
      });
      signal.throwIfAborted();
      const deadline = typeof prepared?.expires_at === 'string' ? Date.parse(prepared.expires_at) : NaN;
      if (typeof prepared?.transfer_id !== 'string' || !prepared.transfer_id || !Number.isFinite(deadline) || !isWorkThreshold(prepared.work_threshold)) {
        status.textContent = prepareFailureMessage;
        return;
      }
      if (deadline <= Date.now()) {
        status.textContent = expiredMessage;
        return;
      }
      const details = {accountId: sender, recipient, amount: draftAmountRaw(amount), balance};
      validateTransferTemplate(prepared.block, prepared.work_root, details);
      if (previous && prepared.block.previous.toUpperCase() !== previous.toUpperCase()) {
        status.textContent = copy.fundingFrontierChanged;
        needsReload = true;
        return;
      }
      expiryTimer = setTimeout(expire, Math.min(deadline - Date.now(), 2_147_483_647));
      return {prepared, details, deadline};
    } catch (error) {
      if (signal.aborted) throw error;
      if (error.status !== 401) status.textContent = error.code ? signingMessage(error.code) : prepareRequestMessage(error);
    }
  }

  async function fundTransfer(sender, draft, signal, local) {
    const target = BigInt(draftAmountRaw(draft.amount));
    funding = true;
    status.textContent = copy.fundingInProgress;
    render();
    const result = await claimQueue.claimForSend(sender, signal, target);
    signal.throwIfAborted();
    if (!result?.reached || local.aborted) {
      needsReload = Boolean(result?.needsReload);
      status.textContent = copy.fundingStopped;
      return;
    }
    balance = result.balance;
    // Acceptance is not confirmation. Wait for the dashboard's confirmed
    // balance rather than treating the last accepted claim as spendable.
    status.textContent = copy.waitingForClaimConfirmation;
    while (BigInt(balance) < target) {
      await new Promise(resolve => setTimeout(resolve, 2_000));
      local.throwIfAborted();
      balance = await refreshBalance(sender, local);
      local.throwIfAborted();
    }
    return prepareDraft(sender, draft, local, result.previous);
  }

  async function submitTransfer(sender, prepared, signature, work, signal, sendRequestId) {
    // Once the POST starts, expiry and cancellation must not imply it was undone.
    // Consume the link ID so it cannot accidentally tag a later manual send.
    activeSendRequestId = undefined;
    clearTimeout(expiryTimer);
    submitting = true;
    status.textContent = copy.sending;
    render();
    status.focus();
    try {
      const result = await apiRequest(`/wallet/${encodeURIComponent(sender)}/transfer`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({transfer_id: prepared.transfer_id, signature, work, ...(sendRequestId ? {send_request_id: sendRequestId} : {})}),
        signal: AbortSignal.any([signal, AbortSignal.timeout(SUBMIT_TIMEOUT_MS)]),
      });
      signal.throwIfAborted();
      if (typeof result?.hash !== 'string' || !/^[a-f\d]{64}$/i.test(result.hash)) {
        throw new Error('Invalid transfer response.');
      }
      const accepted = copy.transferAcceptedReference(result.hash);
      form.reset();
      status.textContent = copy.refreshingBalance(accepted);
      let keepUnlock = false;
      try {
        balance = await refreshBalance(sender, signal);
        signal.throwIfAborted();
        status.textContent = accepted;
        if (unlocked && !unlocked.signal.aborted) {
          // The refresh may still show a confirmed balance from before the send.
          // Anchor the first claim to the accepted send's frontier and balance.
          const claims = await claimQueue.afterSend(sender, signal, {previous: result.hash, balance: prepared.block.balance});
          signal.throwIfAborted();
          needsReload = Boolean(claims?.needsReload);
          keepUnlock = !needsReload && !unlocked.signal.aborted;
        }
      } catch {
        if (signal.aborted) return;
        needsReload = true;
        status.textContent = copy.transferRefreshFailed(accepted);
      } finally {
        if (!signal.aborted && keepUnlock) {
          unlocked?.retain();
          unlocked = undefined; // Queue now owns the remaining unlock.
        }
      }
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      if (error.status === 409) {
        status.textContent = copy.invalidTransferIntent;
      } else if (error.status === 400 && /transfer intent is stale/i.test(error.message)) {
        needsReload = true;
        status.textContent = copy.staleTransferIntent;
      } else if (error.status === 429) {
        status.textContent = rateLimitMessage;
      } else if (error.status === 400) {
        status.textContent = copy.transferRejected;
      } else {
        needsReload = true;
        status.textContent = copy.transferOutcomeUnknown;
      }
    }
  }

  // Fill the form from a send link and start the send only when the link is
  // complete and valid; the review dialog (or passphrase prompt) still gates
  // signing, so nothing is sent without confirmation. Otherwise keep the
  // link's values in the fields and ask the user to correct them.
  let activeSendRequestId;

  function applySendLink({recipient, amount, sendRequestId: requestId, recipientValid, amountValid}) {
    if (!accountId || needsReload || pending) return false;
    recipientInput.value = recipient;
    amountInput.value = amount;
    activeSendRequestId = requestId || undefined;
    refreshValidation();
    if (!recipientValid || !amountValid) {
      status.textContent = copy.sendLinkIncomplete;
      recipientInput.focus();
      return false;
    }
    send({preventDefault() {}});
    return true;
  }

  function cancel() {
    if (submitting || !pending) return;
    if (funding) {
      lock();
      status.textContent = copy.stoppingClaims;
      return;
    }
    discard();
    status.textContent = copy.transferCanceled;
    recipientInput.focus();
  }

  for (const event of ['input', 'change']) {
    form.addEventListener(event, () => {
      refreshValidation();
      if (!pending && !needsReload) status.textContent = '';
    });
  }
  form.addEventListener('reset', () => validate(recipientInput.defaultValue, amountInput.defaultValue));
  form.addEventListener('submit', send);
  cancelButton.addEventListener('click', cancel);
  refreshValidation();
  return {setAccount, updateBalance, reset: () => setAccount(undefined), applySendLink};
}
