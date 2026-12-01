import assert from 'node:assert/strict';
import test from 'node:test';
import {confirmationLabel, historyAccount, historyTimestamp, loadHistory} from '../public/history.mjs';

test('uses a single account ID from the dashboard link', () => {
  assert.equal(historyAccount('?account=account_1'), 'account_1');
  for (const search of ['', '?account=', '?account=..', '?account=a%2Fb', '?account=a&account=b']) {
    assert.equal(historyAccount(search), null);
  }
});

test('keeps unknown confirmation distinct from unconfirmed and formats Unix seconds in UTC', () => {
  assert.equal(confirmationLabel('true'), 'Confirmed');
  assert.equal(confirmationLabel('false'), 'Unconfirmed');
  assert.equal(confirmationLabel(''), 'Unknown');
  assert.equal(historyTimestamp('1710000000'), '2024-03-09T16:00:00.000Z');
  for (const value of ['', 'NaN', 'abc', '99999999999999999']) {
    assert.equal(historyTimestamp(value), null);
  }
});

test('missing or unowned accounts and empty history have distinct messages', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async url => url.includes('/unowned/')
    ? new Response(null, {status: 404})
    : Response.json({account: 'owned', history: []}));
  const status = {textContent: ''};
  const list = {hidden: false, replaceChildren() {}};
  const signal = new AbortController().signal;
  await loadHistory({search: '', status, list, signal});
  assert.match(status.textContent, /wallet dashboard/);
  assert.equal(fetch.mock.callCount(), 0);

  await loadHistory({search: '?account=unowned', status, list, signal});
  assert.match(status.textContent, /not available/);
  assert.equal(list.hidden, true);

  await loadHistory({search: '?account=owned', status, list, signal});
  assert.equal(status.textContent, 'No transactions yet.');
  assert.equal(fetch.mock.calls[1].arguments[0], '/api/wallet/owned/history');
  assert.equal(list.hidden, true);
});
