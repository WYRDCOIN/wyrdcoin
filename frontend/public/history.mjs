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
  field('Amount (raw units)', typeof entry?.amount === 'string' && entry.amount ? entry.amount : 'Unknown');
  field('Timestamp', time);
  field('Confirmation', confirmationLabel(entry?.confirmed));
  return row;
}

export async function loadHistory({search, status, list, signal}) {
  list.hidden = true;
  list.replaceChildren();
  const account = historyAccount(search);
  if (!account) {
    status.textContent = 'Open transaction history from your wallet dashboard to choose an account.';
    return;
  }

  status.textContent = 'Loading transactions…';
  let page;
  try {
    page = await apiRequest(`/wallet/${encodeURIComponent(account)}/history`, {signal});
    signal.throwIfAborted();
  } catch (error) {
    if (signal.aborted || error.status !== 404) throw error;
    status.textContent = 'This account is not available. Go back to your wallet and open its transaction history.';
    return;
  }
  if (page?.account !== account || !Array.isArray(page.history)) {
    throw new Error('Invalid transaction history response.');
  }
  if (!page.history.length) {
    status.textContent = 'No transactions yet.';
    return;
  }

  const document = list.ownerDocument;
  list.replaceChildren(...page.history.map(entry => renderTransaction(document, entry)));
  list.hidden = false;
  status.textContent = '';
}
