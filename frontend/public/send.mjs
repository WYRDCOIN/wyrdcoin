import {apiRequest} from './api.mjs';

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
  let accountId, pending, intent;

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
  }

  function discard() {
    pending?.abort();
    pending = undefined;
    intent = undefined;
    status.textContent = '';
    render();
  }

  function setAccount(id) {
    accountId = id;
    form.reset();
    discard();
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
      if (typeof prepared?.transfer_id !== 'string' || !prepared.transfer_id || !Number.isFinite(expiry)) {
        throw new Error('Invalid transfer response.');
      }
      if (expiry <= Date.now()) {
        status.textContent = 'The prepared transfer expired. Review a new transfer to try again.';
        return;
      }
      intent = {prepared, recipient, amount, expiry: new Date(expiry).toISOString()};
      status.textContent = 'Review the transfer details. No funds have been sent.';
    } catch (error) {
      if (signal.aborted || error.status === 401) return;
      status.textContent = error.status === 400 ? error.message : 'Could not prepare the transfer. Try again.';
    } finally {
      if (pending === operation) {
        pending = undefined;
        render();
        if (intent) get('review-heading').focus();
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
  cancelButton.addEventListener('click', cancel);
  refreshValidation();
  return {setAccount, reset: () => setAccount(undefined)};
}
