import {copy} from './copy.mjs';
import {apiRequest} from './api.mjs';
import {formatWyrd} from './amount.mjs';

const isRaw = value => typeof value === 'string' && /^\d+$/.test(value);

export function readWalletFunds(account, expectedId) {
  if (!account || account.id !== expectedId || !isRaw(account.balance) || !isRaw(account.incoming) || !isRaw(account.total)) {
    throw new Error('Invalid wallet funds response.');
  }
  const {balance, incoming, total} = account;
  return {balance, incoming, total};
}

export async function fetchIncomingPage(account, cursor, signal) {
  const query = cursor ? `?${new URLSearchParams({next: cursor})}` : '';
  const data = await apiRequest(`/wallet/${encodeURIComponent(account)}/incoming${query}`, {signal});
  signal.throwIfAborted();
  if (data?.account !== account || !Array.isArray(data.incoming) || typeof data.next !== 'string' ||
      (cursor && cursor === data.next) || data.incoming.some(entry =>
        typeof entry?.reference !== 'string' || !/^[a-f\d]{64}$/i.test(entry.reference) || !isRaw(entry.amount) ||
        (entry.sender !== undefined && typeof entry.sender !== 'string'))) {
    throw new Error('Invalid incoming transfers response.');
  }
  return data;
}

// The incoming list is informational only. The claim queue owns the single
// accept action and prompts for the passphrase only if needed.
export function createIncomingView({status, list, more, acceptButton, acceptHint}) {
  let account, pending, cursor, seen;

  function showAcceptAction(available) {
    if (acceptButton) acceptButton.hidden = acceptButton.disabled = !available;
    if (acceptHint) acceptHint.hidden = !available;
  }

  function reset() {
    pending?.abort();
    pending = undefined;
    account = undefined;
    cursor = '';
    seen = new Set();
    list.replaceChildren();
    status.textContent = '';
    more.hidden = true;
    more.disabled = false;
    showAcceptAction(false);
  }

  async function loadPage(refreshSignal, hasIncoming = true) {
    if (!account || pending || (more.hidden && !refreshSignal)) return;
    const request = new AbortController();
    pending = request;
    const signal = refreshSignal ? AbortSignal.any([request.signal, refreshSignal]) : request.signal;
    more.disabled = true;
    status.textContent = copy.loadingIncomingTransfers;
    try {
      const data = await fetchIncomingPage(account, cursor, signal);
      for (const {reference, sender, amount} of data.incoming) {
        if (seen.has(reference)) continue;
        const row = list.ownerDocument.createElement('li');
        const fields = list.ownerDocument.createElement('dl');
        for (const [label, value] of [[copy.sourceReference, reference], [copy.sender, sender || copy.unknown], [copy.amount, formatWyrd(amount)]]) {
          const term = list.ownerDocument.createElement('dt');
          const detail = list.ownerDocument.createElement('dd');
          term.textContent = label;
          detail.textContent = value;
          fields.append(term, detail);
        }
        row.append(fields);
        list.append(row);
        seen.add(reference);
      }
      cursor = data.next;
      const available = Boolean(seen.size || cursor);
      showAcceptAction(available);
      status.textContent = available ? '' : copy.noIncomingTransfers;
      more.textContent = copy.loadMoreIncomingTransfers;
      more.hidden = !hasIncoming || !cursor;
      return true;
    } catch (error) {
      if (request.signal.aborted || error.status === 401) return;
      status.textContent = copy.incomingLoadFailed;
      more.textContent = copy.retryIncomingTransfers;
    } finally {
      if (pending === request) {
        pending = undefined;
        more.disabled = false;
      }
    }
  }

  function setAccount(id, hasIncoming = true) {
    reset();
    account = id;
    if (id && !hasIncoming) status.textContent = copy.noIncomingTransfers;
    more.hidden = !hasIncoming;
    more.textContent = copy.showIncomingTransfers;
  }

  reset();
  return {setAccount, loadMore: () => loadPage(), reset, refresh(id, signal, hasIncoming) {
    setAccount(id, hasIncoming);
    return loadPage(signal, hasIncoming);
  }};
}
