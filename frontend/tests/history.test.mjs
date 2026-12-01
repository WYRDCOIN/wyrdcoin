import assert from 'node:assert/strict';
import test from 'node:test';
import {confirmationLabel, createHistoryView, historyAccount, historyTimestamp} from '../public/history.mjs';

function historyFixture() {
  function element() {
    return {
      hidden: false, textContent: '', children: [],
      get childElementCount() { return this.children.length; },
      append(...nodes) { this.children.push(...nodes); },
      replaceChildren() { this.children = []; },
    };
  }
  const status = element();
  const list = Object.assign(element(), {ownerDocument: {createElement: element}});
  const more = {hidden: false, disabled: false};
  const view = createHistoryView({status, list, more});
  const signal = new AbortController().signal;
  return {status, list, more, view, signal};
}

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
  const {status, list, more, view, signal} = historyFixture();
  await view.load('', signal);
  assert.match(status.textContent, /wallet dashboard/);
  assert.equal(fetch.mock.callCount(), 0);

  await view.load('?account=unowned', signal);
  assert.match(status.textContent, /not available/);
  assert.equal(list.hidden, true);

  await view.load('?account=owned', signal);
  assert.equal(status.textContent, 'No transactions yet.');
  assert.equal(fetch.mock.calls[1].arguments[0], '/api/wallet/owned/history');
  assert.equal(list.hidden, true);
  assert.equal(more.hidden, true);
});

test('appends the second page in order, retrying the exact cursor after failure', async t => {
  const next = 'opaque cursor+/=%';
  const {status, list, more, view, signal} = historyFixture();
  let release;
  const fetch = t.mock.method(globalThis, 'fetch', async url => {
    const parsed = new URL(url, 'http://wallet.test');
    assert.equal(parsed.pathname, '/api/wallet/owned/history');
    if (!parsed.search) {
      return Response.json({account: 'owned', history: [{account: 'newest'}, {account: 'boundary'}], next});
    }
    assert.equal(parsed.searchParams.get('next'), next);
    return new Promise(resolve => { release = resolve; });
  });
  const visibleAccounts = () => list.children.map(row => row.children[0].children[1].textContent);
  await view.load('?account=owned', signal);
  assert.deepEqual(visibleAccounts(), ['newest', 'boundary']);
  assert.equal(more.hidden, false);

  const failure = view.loadOlder();
  assert.equal(more.disabled, true);
  await view.loadOlder();
  assert.equal(fetch.mock.callCount(), 2);
  release(new Response(null, {status: 503}));
  await failure;
  assert.deepEqual(visibleAccounts(), ['newest', 'boundary']);
  assert.match(status.textContent, /retry/);
  assert.equal(more.disabled, false);
  assert.equal(more.hidden, false);

  const retry = view.loadOlder();
  assert.equal(fetch.mock.calls[1].arguments[0], fetch.mock.calls[2].arguments[0]);
  release(Response.json({account: 'owned', history: [{account: 'older'}], next: ''}));
  await retry;
  assert.deepEqual(visibleAccounts(), ['newest', 'boundary', 'older']);
  assert.equal(more.hidden, true);
  assert.match(status.textContent, /No more transactions/);
});

test('reset cancels a pending older page and clears history controls', async t => {
  const {status, list, more, view, signal} = historyFixture();
  let olderSignal, release;
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    if (!url.includes('?')) return Response.json({account: 'owned', history: [{account: 'first'}], next: 'next'});
    olderSignal = options.signal;
    return new Promise(resolve => { release = resolve; });
  });
  await view.load('?account=owned', signal);
  const pending = view.loadOlder();
  view.reset();
  assert.equal(olderSignal.aborted, true);
  release(Response.json({account: 'owned', history: [{account: 'stale'}]}));
  await pending;
  assert.deepEqual(list.children, []);
  assert.equal(more.hidden, true);
  assert.equal(status.textContent, '');
});
