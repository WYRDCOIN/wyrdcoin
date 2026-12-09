// Renders the pending transfer and claim intents pushed by the live-update
// stream. The section stays hidden while the list is empty.

import {copy} from './copy.mjs';
import {formatWyrd} from './amount.mjs';

// pendingExpiry renders a server timestamp the way the history page renders
// its own, or null when the value is not a usable timestamp.
export function pendingExpiry(value) {
  if (typeof value !== 'string' || !Number.isFinite(Date.parse(value))) return null;
  return value.replace('T', ' ').replace(/(\.\d+)?Z$/, copy.utc);
}

export function createPendingView({section, list}) {
  function render(entries) {
    list.replaceChildren();
    if (!entries.length) {
      section.hidden = true;
      return;
    }
    for (const entry of entries) {
      const row = list.ownerDocument.createElement('li');
      const fields = list.ownerDocument.createElement('dl');
      const kind = entry.type === 'claim' ? copy.pendingClaim : copy.pendingTransfer;
      const counterparty = entry.type === 'claim' ? entry.source : entry.recipient;
      for (const [label, value] of [
        [copy.pendingType, kind],
        [entry.type === 'claim' ? copy.pendingSource : copy.pendingRecipient, counterparty],
        [copy.amount, formatWyrd(entry.amount)],
        [copy.pendingExpires, pendingExpiry(entry.expiresAt) ?? copy.unknown],
      ]) {
        const term = list.ownerDocument.createElement('dt');
        const detail = list.ownerDocument.createElement('dd');
        term.textContent = label;
        detail.textContent = value;
        fields.append(term, detail);
      }
      row.append(fields);
      list.append(row);
    }
    section.hidden = false;
  }

  function reset() {
    section.hidden = true;
    list.replaceChildren();
  }

  reset();
  return {setPending: render, reset};
}