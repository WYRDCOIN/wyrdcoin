import assert from 'node:assert/strict';
import test from 'node:test';
import {createIncomingView, readWalletFunds} from '../public/incoming.mjs';
import {formatWyrd} from '../public/amount.mjs';

function fixture() {
  const element = () => ({
    textContent: '', children: [],
    append(...nodes) { this.children.push(...nodes); },
    replaceChildren() { this.children = []; },
    addEventListener(event, listener) { this[event] = listener; },
    setAttribute(name, value) { this[name] = value; },
  });
  const status = element();
  const list = {...element(), ownerDocument: {createElement: element}};
  const more = element();
  const acceptButton = element();
  const acceptHint = element();
  const view = createIncomingView({status, list, more, acceptButton, acceptHint});
  return {status, list, more, acceptButton, acceptHint, view};
}

test('reads exact server amounts and does not substitute zero for unknown incoming funds', () => {
  const account = {id: 'owned', balance: '900719925474099312345', incoming: '40', total: '900719925474099312385'};
  assert.deepEqual(readWalletFunds(account, 'owned'), {balance: account.balance, incoming: account.incoming, total: account.total});
  for (const incoming of [undefined, null, '', 0]) {
    assert.throws(() => readWalletFunds({...account, incoming}, 'owned'), /Invalid wallet funds/);
  }
  assert.throws(() => readWalletFunds(account, 'unowned'), /Invalid wallet funds/);
});

test('incoming details are lazy, paginate, and preserve rendered entries after a failed page', async t => {
  const entries = [
    {reference: 'A'.repeat(64), sender: '<b>sender</b>', amount: '900719925474099312345'},
    {reference: 'B'.repeat(64), amount: '40'},
  ];
  let page = 0;
  const fetch = t.mock.method(globalThis, 'fetch', async url => {
    if (page++ === 0) {
      assert.equal(url, '/api/wallet/owned/incoming');
      return Response.json({account: 'owned', incoming: [entries[0]], next: '1'});
    }
    assert.equal(url, '/api/wallet/owned/incoming?next=1');
    if (page === 2) return new Response(null, {status: 503});
    return Response.json({account: 'owned', incoming: [entries[1]], next: ''});
  });
  const {status, list, more, view} = fixture();
  view.setAccount('owned');
  assert.equal(fetch.mock.callCount(), 0);
  await view.loadMore();
  assert.equal(list.children[0].children[0].children[3].textContent, '<b>sender</b>');
  assert.equal(list.children[0].children[0].children[5].textContent, formatWyrd(entries[0].amount));
  await view.loadMore();
  assert.equal(list.children.length, 1);
  assert.match(status.textContent, /could not load/i);
  assert.equal(more.hidden, false);
  await view.loadMore();
  assert.equal(list.children.length, 2);
  assert.equal(list.children[1].children[0].children[3].textContent, 'Unknown');
  assert.equal(more.hidden, true);
  view.reset();
  assert.deepEqual(list.children, []);
});

test('confirmed zero incoming hides the list button without requesting details', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected incoming request'));
  const {status, more, acceptButton, acceptHint, view} = fixture();
  view.setAccount('owned', false);
  assert.equal(status.textContent, 'No incoming transfers yet.');
  assert.equal(more.hidden, true);
  assert.equal(acceptButton.hidden, true);
  assert.equal(acceptHint.hidden, true);
  await view.loadMore();
  assert.equal(fetch.mock.callCount(), 0);
  view.setAccount('owned', true);
  assert.equal(more.hidden, false);
});

test('the incoming list is display-only and enables the single accept action', async t => {
  const entry = {reference: 'A'.repeat(64), amount: '900719925474099312345'};
  t.mock.method(globalThis, 'fetch', async () => Response.json({account: 'owned', incoming: [entry], next: ''}));
  const {list, acceptButton, acceptHint, view} = fixture();
  assert.equal(acceptButton.hidden, true);
  assert.equal(acceptButton.disabled, true);
  await view.refresh('owned', new AbortController().signal, true);
  assert.equal(acceptButton.hidden, false);
  assert.equal(acceptButton.disabled, false);
  assert.equal(acceptHint.hidden, false);
  // Rows carry details only; accepting is one wallet-level action, not per row.
  assert.equal(list.children[0].children.length, 1);
  view.reset();
  assert.equal(acceptButton.hidden, true);
  assert.equal(acceptButton.disabled, true);
  assert.equal(acceptHint.hidden, true);
});

test('empty incoming transfers are not reported as a failed read', async t => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({account: 'owned', incoming: [], next: ''}));
  const {status, more, acceptButton, view} = fixture();
  view.setAccount('owned');
  await view.loadMore();
  assert.equal(status.textContent, 'No incoming transfers yet.');
  assert.equal(acceptButton.hidden, true);
  assert.equal(acceptButton.disabled, true);
  assert.equal(more.hidden, true);
});
