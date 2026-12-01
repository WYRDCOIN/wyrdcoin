import {apiRequest} from './api.mjs';

export function historyAccount(search) {
  const accounts = new URLSearchParams(search).getAll('account');
  return accounts.length === 1 && /^[a-z0-9_-]{1,128}$/i.test(accounts[0]) ? accounts[0] : null;
}

export function historyTimestamp(seconds) {
  if (typeof seconds !== 'string' || !/^\d+$/.test(seconds)) return null;
  const date = new Date(Number(seconds) * 1000);
  return Number.isFinite(date.getTime()) ? date.toISOString() : null;
}

export function confirmationLabel(confirmed) {
  if (confirmed === 'true') return 'Confirmed';
  if (confirmed === 'false') return 'Unconfirmed';
  return 'Unknown';
}

function renderTransaction(document, entry) {
  const row = document.createElement('li');
  const details = document.createElement('dl');
  row.append(details);

  function field(label, value) {
    const term = document.createElement('dt');
    const description = document.createElement('dd');
    term.textContent = label;
    if (typeof value === 'string') description.textContent = value;
    else description.append(value);
    details.append(term, description);
  }

  const timestamp = historyTimestamp(entry?.timestamp);
  let time = 'Unknown';
  if (timestamp) {
    time = document.createElement('time');
    time.dateTime = timestamp;
    time.textContent = timestamp.replace('T', ' ').replace('.000Z', ' UTC');
  }

  field('Counterparty', typeof entry?.account === 'string' && entry.account ? entry.account : 'Unknown');
  field('Amount', typeof entry?.amount === 'string' && entry.amount ? entry.amount : 'Unknown');
  field('Timestamp', time);
  field('Confirmation', confirmationLabel(entry?.confirmed));
  return row;
}

export async function fetchHistoryPage(account, cursor, signal) {
  const query = cursor ? `?${new URLSearchParams({next: cursor})}` : '';
  const page = await apiRequest(`/wallet/${encodeURIComponent(account)}/history${query}`, {signal});
  signal.throwIfAborted();
  if (page?.account !== account || !Array.isArray(page.history) ||
      (page.next != null && typeof page.next !== 'string') || (cursor && page.next === cursor)) {
    throw new Error('Invalid transaction history response.');
  }
  return {entries: page.history, next: page.next ?? ''};
}

export function createHistoryView({status, list, more}) {
  let current;

  function reset() {
    current?.olderRequest?.abort();
    current = undefined;
    list.hidden = true;
    list.replaceChildren();
    more.hidden = true;
    more.disabled = false;
    status.textContent = '';
  }

  function appendEntries(entries) {
    list.append(...entries.map(entry => renderTransaction(list.ownerDocument, entry)));
    list.hidden = list.childElementCount === 0;
  }

  async function load(search, signal) {
    reset();
    const account = historyAccount(search);
    if (!account) {
      status.textContent = 'Open transaction history from your wallet dashboard to choose an account.';
      return;
    }
    const view = {account, next: ''};
    current = view;
    status.textContent = 'Loading transactions…';
    let page;
    try {
      page = await fetchHistoryPage(account, '', signal);
    } catch (error) {
      if (current !== view || signal.aborted || error.status !== 404) throw error;
      status.textContent = 'This account is not available. Go back to your wallet and open its transaction history.';
      return;
    }
    if (current !== view) return;
    appendEntries(page.entries);
    view.next = page.next;
    more.hidden = !view.next;
    status.textContent = page.entries.length ? '' : view.next ? 'No transactions on this page.' : 'No transactions yet.';
  }

  async function loadOlder() {
    const view = current;
    if (!view?.next || view.olderRequest) return;
    const request = new AbortController();
    view.olderRequest = request;
    more.disabled = true;
    status.textContent = 'Loading older transactions…';
    try {
      const page = await fetchHistoryPage(view.account, view.next, request.signal);
      if (current !== view) return;
      appendEntries(page.entries);
      view.next = page.next;
      const count = page.entries.length;
      const message = count === 1 ? 'Loaded 1 older transaction.' : `Loaded ${count} older transactions.`;
      status.textContent = view.next ? message : `${message} No more transactions.`;
    } catch (error) {
      if (current !== view || request.signal.aborted || error.status === 401) return;
      status.textContent = 'Could not load older transactions. Use “Load older transactions” to retry.';
    } finally {
      if (current === view) {
        view.olderRequest = undefined;
        more.disabled = false;
        more.hidden = !view.next;
      }
    }
  }

  return {load, loadOlder, reset};
}
