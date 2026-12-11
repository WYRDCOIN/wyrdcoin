import {copy, applyPageCopy} from './copy.mjs';
import {apiRequest, sessionEvents} from './api.mjs';
import {createClaimQueue} from './claim-queue.mjs';
import {createEnrollmentPayload, enrollmentPath, saveEnrollment} from './enrollment-client.mjs';
import {createHistoryView, fetchHistoryPage} from './history.mjs';
import {createIncomingView, readWalletFunds} from './incoming.mjs';
import {createLiveUpdates} from './live-updates.mjs';
import {createPendingView} from './pending.mjs';
import {createPassphraseDialog} from './passphrase-dialog.mjs';
import {createRepresentativeView} from './representative.mjs';
import {createSendView} from './send.mjs';
import {takeSendLink} from './send-link.mjs';
import {clearWalletUnlock} from './wallet-unlock.mjs';
import {formatWyrd} from './amount.mjs';

applyPageCopy(document);

const status = document.querySelector('#session-status');
const signIn = document.querySelector('#sign-in');
const retry = document.querySelector('#retry-session');
const wallet = document.querySelector('#wallet-content');
const signOut = document.querySelector('#sign-out');
const setup = document.querySelector('#wallet-setup');
const enrollButton = document.querySelector('#enroll-wallet');
const dialog = document.querySelector('#wallet-passphrase');
const requestPassphrase = dialog ? createPassphraseDialog(dialog) : null;
const overview = document.querySelector('#wallet-overview');
const walletAccount = document.querySelector('#wallet-account');
const walletBalance = document.querySelector('#wallet-balance');
const walletTotal = document.querySelector('#wallet-total');
const walletIncoming = document.querySelector('#wallet-incoming');
const incomingControls = document.querySelector('#incoming-controls');
const lockState = document.querySelector('#wallet-lock-state');
const unlockAccept = document.querySelector('#unlock-accept');
const queueSection = document.querySelector('#claim-queue');
const lockButton = document.querySelector('#claim-queue-stop');
const sendSection = document.querySelector('#wallet-send');
const representativeSection = document.querySelector('#representative-control');
const incomingList = document.querySelector('#incoming-entries');
const liveStatus = document.querySelector('#live-status');
// The pending section only exists on the wallet dashboard; other pages (for
// example transaction history) must load without it.
const pendingSection = document.querySelector('#wallet-pending');
const pendingList = document.querySelector('#pending-entries');
const pendingView = pendingSection && pendingList
  ? createPendingView({section: pendingSection, list: pendingList})
  : null;
let walletOperation;
let liveUpdates;
let liveIncoming;

// Own the page's write flow from prepare through review and reconciliation.
function beginOperation(kind) {
  if (walletOperation) return;
  walletOperation = kind;
  sendSection.inert = kind !== 'send';
  incomingControls.inert = true;
  return () => {
    walletOperation = undefined;
    sendSection.inert = false;
    incomingControls.inert = false;
  };
}

const claimQueue = queueSection ? createClaimQueue({
  status: document.querySelector('#claim-queue-status'),
  stop: lockButton,
  beginOperation: () => beginOperation('queue'),
  refreshWallet: refreshAfterClaim,
  requestPassphrase,
  onLockChange(locked) {
    const message = locked ? copy.walletLocked : copy.walletUnlocked;
    if (lockState.textContent !== message) lockState.textContent = message;
    if (unlockAccept) unlockAccept.textContent = locked ? copy.unlockWalletToAccept : copy.acceptFunds;
  },
}) : null;
const representativeView = representativeSection ? createRepresentativeView({
  section: representativeSection,
  button: document.querySelector('#representative-change'),
  current: document.querySelector('#representative-current'),
  status: document.querySelector('#representative-status'),
  claimQueue,
}) : null;
lockButton?.addEventListener('click', () => lockState.focus());
// Accepting pending funds is one explicit action: unlock the wallet when it
// is locked, then accept every pending incoming transfer. While the wallet
// stays unlocked, new transfers are accepted automatically.
unlockAccept?.addEventListener('click', () => claimQueue.acceptPending(unlockAccept));
const incomingMore = document.querySelector('#incoming-more');
const incomingView = incomingMore ? createIncomingView({
  status: document.querySelector('#incoming-status'),
  list: incomingList,
  more: incomingMore,
  acceptButton: unlockAccept,
}) : null;
incomingMore?.addEventListener('click', incomingView.loadMore);
const sendView = sendSection ? createSendView(sendSection, {
  refreshBalance, claimQueue, requestPassphrase,
  requestConfirmation: (options, signal) => requestPassphrase({...options, confirmationOnly: true}, signal),
  beginOperation: () => beginOperation('send'),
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

function clearWallet(preserveUnlock = false) {
  if (!preserveUnlock) clearWalletUnlock();
  wallet.hidden = true;
  if (setup) setup.hidden = true;
  if (overview) overview.hidden = true;
  liveUpdates?.stop();
  historyView?.reset();
  incomingView?.reset();
  pendingView?.reset();
  representativeView?.reset();
  claimQueue?.reset(preserveUnlock);
  sendView?.reset();
  if (historyLink) {
    historyLink.hidden = true;
    historyLink.href = '/history.html';
  }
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
  status.textContent = copy.youAreSignedOut;
}

sessionEvents.addEventListener('signed-out', showSignedOut);

function renderFunds(account, expectedId) {
  const {balance, incoming, total} = readWalletFunds(account, expectedId);
  liveIncoming = incoming;
  walletTotal.textContent = formatWyrd(total);
  walletBalance.textContent = formatWyrd(balance);
  walletIncoming.textContent = formatWyrd(incoming);
  return {balance, incoming, hasIncoming: /[1-9]/.test(incoming)};
}

async function refreshBalance(accountId, signal) {
  signal = AbortSignal.any([signal, AbortSignal.timeout(15_000)]);
  const data = await apiRequest('/wallet', {signal});
  signal.throwIfAborted();
  const {balance, incoming, hasIncoming} = renderFunds(data?.accounts?.[0], accountId);
  sendView.updateBalance(balance, incoming);
  if (hasIncoming) await incomingView.refresh(accountId, signal, hasIncoming);
  else incomingView.setAccount(accountId, hasIncoming);
  return balance;
}

// Apply a live balance push. Active send and claim flows own the display and
// refresh themselves, so live updates are skipped while one is running; the
// next snapshot after a reconnect resynchronizes the page.
function applyLiveBalance(funds) {
  const accountId = walletAccount.textContent;
  if (walletOperation || overview.hidden || funds.id !== accountId) return;
  const previous = liveIncoming;
  const {balance, incoming, hasIncoming} = renderFunds(funds, accountId);
  sendView.updateBalance(balance, incoming);
  if (incoming === previous) return;
  if (hasIncoming) void incomingView.refresh(accountId, new AbortController().signal, true);
  else incomingView.setAccount(accountId, false);
}

function startLiveUpdates() {
  liveUpdates?.stop();
  liveUpdates = createLiveUpdates({
    onMessage(update) {
      if (update.type === 'pending' || update.type === 'snapshot') pendingView?.setPending(update.pending);
      if (update.type === 'balance' || update.type === 'snapshot') applyLiveBalance(update.balance);
    },
    onStatus(state) {
      if (!liveStatus) return;
      liveStatus.textContent = state === 'reconnecting' ? copy.liveUpdatesReconnecting
        : state === 'unavailable' ? copy.liveUpdatesUnavailable : '';
    },
  });
  liveUpdates.start();
}

async function refreshAfterClaim(accountId, operationSignal, checkHistory) {
  const signal = AbortSignal.any([operationSignal, AbortSignal.timeout(15_000)]);
  const data = await apiRequest('/wallet', {signal});
  signal.throwIfAborted();
  const {balance, incoming, hasIncoming} = renderFunds(data?.accounts?.[0], accountId);
  const [incomingLoaded] = await Promise.all([
    incomingView.refresh(accountId, signal, hasIncoming),
    checkHistory ? fetchHistoryPage(accountId, '', signal) : undefined,
  ]);
  signal.throwIfAborted();
  if (!incomingLoaded) throw new Error('Could not refresh incoming transfers.');
  sendView.updateBalance(balance, incoming);
  return balance;
}

async function checkSession(setupMessage = '') {
  sessionCheck?.abort();
  const check = new AbortController();
  sessionCheck = check;
  const {signal} = check;
  signIn.hidden = true;
  retry.hidden = true;
  clearWallet(true);
  status.textContent = copy.checkingYourSession;
  let signedIn = false;
  try {
    await apiRequest('/auth/me', {signal});
    signal.throwIfAborted();
    signedIn = true;
    wallet.hidden = false;
    status.textContent = copy.loadingYourWallet;
    const enrollment = await apiRequest(enrollmentPath, {signal});
    signal.throwIfAborted();
    if (typeof enrollment?.account_id !== 'string') throw new Error('Invalid enrollment response.');
    if (!enrollment.account_id) {
      clearWalletUnlock();
      if (setup) setup.hidden = false;
      if (historyStatus) historyStatus.textContent = copy.historyRequiresSetup;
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
        status.textContent = copy.walletAccountMissing;
        retry.hidden = false;
        return;
      }
      const {balance, incoming, hasIncoming} = renderFunds(account, enrollment.account_id);
      walletAccount.textContent = account.id;
      sendView.setAccount(account.id, balance, incoming);
      if (hasIncoming) void incomingView.refresh(account.id, signal, hasIncoming);
      else incomingView.setAccount(account.id, hasIncoming);
      claimQueue?.setAccount(account.id);
      representativeView?.setAccount(account.id);
      void claimQueue?.restoreUnlock();
      historyLink.href = `/history.html?${new URLSearchParams({account: account.id})}`;
      historyLink.hidden = false;
      overview.hidden = false;
      // A send link only pre-fills and starts the send flow; its review
      // dialog or passphrase prompt still confirms before anything is sent.
      const sendLink = takeSendLink();
      if (sendLink) sendView.applySendLink(sendLink);
      startLiveUpdates();
    }
    status.textContent = '';
  } catch (error) {
    if (signal.aborted || error.status === 401) return;
    const unavailable = error.name === 'APIError' && (error.status == null || [502, 503, 504].includes(error.status));
    if (historyStatus) historyStatus.textContent = '';
    status.textContent = unavailable ? copy.serviceUnavailable
      : !signedIn ? copy.sessionCheckFailed
      : historyStatus ? copy.historyLoadFailed : copy.walletLoadFailed;
    retry.hidden = false;
  } finally {
    if (sessionCheck === check) sessionCheck = undefined;
  }
}

async function enroll() {
  if (enrolling) return;
  if (!globalThis.isSecureContext || typeof Worker !== 'function') {
    status.textContent = copy.setupBrowserRequired;
    return;
  }
  let passphrase;
  const operation = new AbortController();
  enrolling = operation;
  const {signal} = operation;
  let submitting = false;
  try {
    passphrase = await requestPassphrase({title: copy.setUpYourWallet, action: copy.createWallet, setup: true,
      description: copy.setupDialogDescription}, signal);
    signal.throwIfAborted();
    if (!passphrase) return;
    enrollButton.disabled = true;
    status.textContent = copy.preparingYourWallet;
    const {challenge} = await apiRequest(`${enrollmentPath}/challenge`, {method: 'POST', signal});
    const pending = createEnrollmentPayload(passphrase, challenge, signal);
    passphrase = '';
    const payload = await pending;
    signal.throwIfAborted();
    submitting = true;
    status.textContent = copy.savingYourEncryptedWalletBackup;
    await saveEnrollment(payload, signal);
    signal.throwIfAborted();
    await checkSession();
  } catch (error) {
    if (signal.aborted || error.status === 401) return;
    if (submitting || error.status === 409) {
      // A lost response does not mean enrollment failed. Read status before
      // allowing another attempt, and never retry a write automatically.
      await checkSession(copy.setupNotSaved);
    } else {
      status.textContent = copy.setupFailed;
    }
  } finally {
    passphrase = '';
    if (enrolling === operation) {
      enrolling = undefined;
      enrollButton.disabled = false;
    }
  }
}

async function logout() {
  if (signOut.disabled) return;
  signOut.disabled = true;
  sessionCheck?.abort();
  enrolling?.abort();
  clearWalletUnlock();
  sendView?.reset();
  claimQueue?.reset();
  status.textContent = copy.signingOut;
  try {
    await apiRequest('/auth/logout', {method: 'POST'});
    showSignedOut();
  } catch (error) {
    if (error.status !== 401) {
      status.textContent = sendView && !wallet.hidden && !overview.hidden
        ? copy.signOutFailedWithWallet
        : copy.signOutFailed;
    }
  } finally {
    signOut.disabled = false;
  }
}

retry.addEventListener('click', () => checkSession());
signOut.addEventListener('click', logout);
enrollButton?.addEventListener('click', enroll);
window.addEventListener('pagehide', () => {
  sessionCheck?.abort();
  enrolling?.abort();
  clearWallet(true);
});
window.addEventListener('pageshow', event => {
  if (event.persisted) checkSession();
});
checkSession();
