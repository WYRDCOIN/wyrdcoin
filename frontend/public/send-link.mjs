import {parseWyrd} from './amount.mjs';
import {validateRecipient} from './wallet-signing.mjs';

// Send links carry a recipient and an amount as query parameters on the
// dashboard URL, for example /?to=<account id>&amount=<WYRD>. Both parameters
// are parsed even when only one is present so an incomplete link can be shown
// to the user for correction; a send is only started automatically when both
// values are present and valid.
export function parseSendLink(search) {
  const params = new URLSearchParams(typeof search === 'string' ? search : '');
  // Canonical account IDs are lowercase, so trim and normalize the case.
  const recipient = (params.get('to') ?? '').trim().toLowerCase();
  const amount = (params.get('amount') ?? '').trim();
  const sendRequestId = (params.get('send_request_id') ?? '').trim();
  if (recipient === '' && amount === '' && sendRequestId === '') return null;
  let recipientValid = false;
  if (recipient !== '') {
    try {
      validateRecipient(recipient);
      recipientValid = true;
    } catch {
      // The value is filled into the form for correction instead.
    }
  }
  return {
    recipient,
    amount,
    sendRequestId,
    recipientValid,
    amountValid: amount !== '' && parseWyrd(amount) !== null,
  };
}

export function stripSendLinkParams(search) {
  const params = new URLSearchParams(typeof search === 'string' ? search : '');
  params.delete('to');
  params.delete('amount');
  params.delete('send_request_id');
  return params.toString();
}

// Read a send link from the current page and remove it from the address bar so
// a reload or a re-shared URL never starts the send flow a second time. The
// link is never applied on its own; the send view still shows its review
// dialog (or passphrase prompt) before anything is signed.
export function takeSendLink() {
  const location = globalThis.window?.location;
  if (!location) return null;
  const link = parseSendLink(location.search);
  if (!link) return null;
  const remaining = stripSendLinkParams(location.search);
  const url = `${location.pathname ?? ''}${remaining ? `?${remaining}` : ''}${location.hash ?? ''}`;
  const {history} = globalThis;
  history?.replaceState?.(history.state ?? null, '', url);
  return link;
}