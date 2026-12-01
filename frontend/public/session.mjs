import {apiRequest, sessionEvents} from './api.mjs';
import {createClaimView} from './claim.mjs';
import {createClaimQueue} from './claim-queue.mjs';
import {createEnrollmentPayload, enrollmentPath, saveEnrollment} from './enrollment-client.mjs';
import {createHistoryView, fetchHistoryPage} from './history.mjs';
import {createIncomingView, readWalletFunds} from './incoming.mjs';
import {setupPassphraseValidation} from './passphrase-validation.mjs';
import {setupPassphraseVisibility} from './passphrase-visibility.mjs';
import {createSendView} from './send.mjs';
import {createWalletPreferences} from './wallet-preferences.mjs';

const status = document.querySelector('#session-status');
const signIn = document.querySelector('#sign-in');
const retry = document.querySelector('#retry-session');
const wallet = document.querySelector('#wallet-content');
const signOut = document.querySelector('#sign-out');
const setup = document.querySelector('#wallet-setup');
const form = document.querySelector('#enroll-wallet');
const validatePassphrases = form ? setupPassphraseValidation(form) : null;
const overview = document.querySelector('#wallet-overview');
const walletAccount = document.querySelector('#wallet-account');
const walletBalance = document.querySelector('#wallet-balance');
const walletTotal = document.querySelector('#wallet-total');
const walletIncoming = document.querySelector('#wallet-incoming');
const claimSection = document.querySelector('#wallet-claim');
const queueSection = document.querySelector('#claim-queue');
const sendSection = document.querySelector('#wallet-send');
const incomingList = document.querySelector('#incoming-entries');
let walletOperation;

// Own the page's write flow from prepare through review and reconciliation.
function beginOperation(kind) {
  if (walletOperation) return;
  walletOperation = kind;
  sendSection.inert = kind !== 'send';
  incomingList.inert = kind !== 'claim';
  claimSection.inert = kind !== 'claim';
  return () => {
    walletOperation = undefined;
    sendSection.inert = false;
    incomingList.inert = false;
    claimSection.inert = false;
  };
}

const claimQueue = queueSection ? createClaimQueue({
  status: document.querySelector('#claim-queue-status'),
  stop: document.querySelector('#claim-queue-stop'),
  beginOperation: () => beginOperation('queue'),
  async refreshWallet(accountId, signal, checkHistory) {
    const balance = await refreshAfterClaim(accountId, signal, checkHistory);
    signal.throwIfAborted();
    claimView.setAccount(accountId, balance);
  },
}) : null;
const claimView = claimSection ? createClaimView(claimSection, {
  refreshWallet: refreshAfterClaim, beginOperation: () => beginOperation('claim'), claimBatch: claimQueue,
}) : null;
const preferences = queueSection ? createWalletPreferences({
  checkbox: document.querySelector('#claim-queue-auto'),
  status: document.querySelector('#claim-queue-preference-status'),
  setAutoClaim: claimQueue.setEnabled,
}) : null;
const incomingMore = document.querySelector('#incoming-more');
const incomingView = incomingMore ? createIncomingView({
  status: document.querySelector('#incoming-status'),
  list: incomingList,
  more: incomingMore,
  reviewClaim: claimView?.prepare,
}) : null;
incomingMore?.addEventListener('click', incomingView.loadMore);
const sendView = sendSection ? createSendView(sendSection, {
  refreshBalance, beginOperation: () => beginOperation('send'),
}) : null;
const historyLink = document.querySelector('#history-link');
const historyStatus = document.querySelector('#history-status');
const historyMore = document.querySelector('#history-more');
const historyView = historyStatus ? createHistoryView({
  status: historyStatus,
  list: document.querySelector('#history-entries'),
  more: historyMore,
}) : null;
historyMore?.addEventListener('click', historyView.loadOlder);
let sessionCheck, enrolling;

function clearWallet() {
  wallet.hidden = true;
  if (setup) setup.hidden = true;
  if (overview) overview.hidden = true;
  historyView?.reset();
  incomingView?.reset();
  claimView?.reset();
  claimQueue?.reset();
  preferences?.reset();
  sendView?.reset();
  if (historyLink) {
    historyLink.hidden = true;
    historyLink.href = '/history.html';
  }
  form?.reset();
  for (const field of wallet.querySelectorAll('[data-wallet-data]')) {
    field.replaceChildren();
  }
}

function showSignedOut() {
  sessionCheck?.abort();
  enrolling?.abort();
  clearWallet();
  retry.hidden = true;
  signIn.hidden = false;
  status.textContent = 'You are signed out.';
}

sessionEvents.addEventListener('signed-out', showSignedOut);

function renderFunds(account, expectedId) {
  const {balance, incoming, total} = readWalletFunds(account, expectedId);
  walletTotal.textContent = total;
  walletBalance.textContent = balance;
  walletIncoming.textContent = incoming;
  return {balance, hasIncoming: /[1-9]/.test(incoming)};
}

async function refreshBalance(accountId, signal) {
  const data = await apiRequest('/wallet', {signal});
  signal.throwIfAborted();
  const {balance, hasIncoming} = renderFunds(data?.accounts?.[0], accountId);
  incomingView.setAccount(accountId, hasIncoming);
  claimView?.setAccount(accountId, balance);
  return balance;
}

async function refreshAfterClaim(accountId, operationSignal, checkHistory) {
  const signal = AbortSignal.any([operationSignal, AbortSignal.timeout(15_000)]);
  const data = await apiRequest('/wallet', {signal});
  signal.throwIfAborted();
  const {balance, hasIncoming} = renderFunds(data?.accounts?.[0], accountId);
  const [incomingLoaded] = await Promise.all([
    incomingView.refresh(accountId, signal, hasIncoming),
    checkHistory ? fetchHistoryPage(accountId, '', signal) : undefined,
  ]);
  signal.throwIfAborted();
  if (!incomingLoaded) throw new Error('Could not refresh incoming transfers.');
  sendView.updateBalance(balance);
  return balance;
}

async function checkSession(setupMessage = '') {
  sessionCheck?.abort();
  const check = new AbortController();
  sessionCheck = check;
  const {signal} = check;
  signIn.hidden = true;
  retry.hidden = true;
  clearWallet();
  status.textContent = 'Checking your session…';
  let signedIn = false;
  try {
    await apiRequest('/auth/me', {signal});
    signal.throwIfAborted();
    signedIn = true;
    wallet.hidden = false;
    status.textContent = 'Loading your wallet…';
    const enrollment = await apiRequest(enrollmentPath, {signal});
    signal.throwIfAborted();
    if (typeof enrollment?.account_id !== 'string') throw new Error('Invalid enrollment response.');
    if (!enrollment.account_id) {
      if (setup) setup.hidden = false;
      if (historyStatus) historyStatus.textContent = 'Set up your wallet on the dashboard first.';
      status.textContent = setupMessage;
      return;
    }
    if (historyStatus) {
      status.textContent = '';
      await historyView.load(window.location.search, signal);
    } else {
      const data = await apiRequest('/wallet', {signal});
      signal.throwIfAborted();
      const account = data?.accounts?.[0];
      if (!account) {
        status.textContent = 'No wallet account was returned.';
        retry.hidden = false;
        return;
      }
      const {balance, hasIncoming} = renderFunds(account, enrollment.account_id);
      walletAccount.textContent = account.id;
      sendView.setAccount(account.id, balance);
      incomingView.setAccount(account.id, hasIncoming);
      claimView?.setAccount(account.id, balance);
      claimQueue?.setAccount(account.id);
      void preferences?.load(account.id);
      historyLink.href = `/history.html?${new URLSearchParams({account: account.id})}`;
      historyLink.hidden = false;
      overview.hidden = false;
    }
    status.textContent = '';
  } catch (error) {
    if (signal.aborted || error.status === 401) return;
    const unavailable = error.name === 'APIError' && (error.status == null || [502, 503, 504].includes(error.status));
    if (historyStatus) historyStatus.textContent = '';
    status.textContent = unavailable ? 'The wallet service is unavailable. Try again.'
      : !signedIn ? 'Could not check your session. Try again.'
      : historyStatus ? 'Could not load transaction history. Try again.' : 'Could not load your wallet. Try again.';
    retry.hidden = false;
  } finally {
    if (sessionCheck === check) sessionCheck = undefined;
  }
}

async function enroll(event) {
  event.preventDefault();
  if (enrolling) return;
  if (!globalThis.isSecureContext || typeof Worker !== 'function') {
    status.textContent = 'Wallet setup requires HTTPS or localhost and a current browser.';
    form.reset();
    return;
  }
  if (!validatePassphrases()) {
    form.reportValidity();
    return;
  }
  let passphrase = document.querySelector('#new-passphrase').value;
  const operation = new AbortController();
  enrolling = operation;
  const {signal} = operation;
  const fields = form.querySelector('fieldset');
  fields.disabled = true;
  form.reset();
  let submitting = false;
  status.textContent = 'Preparing your wallet…';
  try {
    const {challenge} = await apiRequest(`${enrollmentPath}/challenge`, {method: 'POST', signal});
    const pending = createEnrollmentPayload(passphrase, challenge, signal);
    passphrase = '';
    const payload = await pending;
    signal.throwIfAborted();
    submitting = true;
    status.textContent = 'Saving your encrypted wallet backup…';
    await saveEnrollment(payload, signal);
    signal.throwIfAborted();
    await checkSession();
  } catch (error) {
    if (signal.aborted || error.status === 401) return;
    if (submitting || error.status === 409) {
      // A lost response does not mean enrollment failed. Read status before
      // allowing another attempt, and never retry a write automatically.
      await checkSession('No wallet was saved. Enter your passphrase to try again.');
    } else {
      status.textContent = 'Could not prepare your wallet. Enter your passphrase to try again.';
    }
  } finally {
    passphrase = '';
    if (enrolling === operation) {
      enrolling = undefined;
      fields.disabled = false;
    }
  }
}

async function logout() {
  if (signOut.disabled) return;
  signOut.disabled = true;
  sessionCheck?.abort();
  enrolling?.abort();
  form?.reset();
  sendView?.reset();
  claimView?.reset();
  claimQueue?.reset();
  preferences?.reset();
  status.textContent = 'Signing out…';
  try {
    await apiRequest('/auth/logout', {method: 'POST'});
    showSignedOut();
  } catch (error) {
    if (error.status !== 401) {
      status.textContent = sendView && !wallet.hidden && !overview.hidden
        ? 'Could not confirm sign-out. Try again, or reload your wallet and check transaction history before sending.'
        : 'Could not confirm sign-out. Try again.';
    }
  } finally {
    signOut.disabled = false;
  }
}

retry.addEventListener('click', () => checkSession());
signOut.addEventListener('click', logout);
if (form) {
  setupPassphraseVisibility(form);
  form.addEventListener('submit', enroll);
}
window.addEventListener('pagehide', () => {
  sessionCheck?.abort();
  enrolling?.abort();
  clearWallet();
});
window.addEventListener('pageshow', event => {
  if (event.persisted) checkSession();
});
checkSession();
