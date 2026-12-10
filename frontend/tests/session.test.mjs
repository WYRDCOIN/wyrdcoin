// Regression coverage for the page wiring in session.mjs. The transaction
// history page only contains a subset of the dashboard's elements; the module
// must initialize and load history there without dashboard-only sections.
import test from 'node:test';
import assert from 'node:assert/strict';

function stubElement() {
  const el = {
    hidden: false,
    textContent: '',
    disabled: false,
    href: '',
    inert: false,
    children: [],
    get childElementCount() { return el.children.length; },
    append(...nodes) { el.children.push(...nodes); },
    replaceChildren(...nodes) { el.children = [...nodes]; },
    addEventListener() {},
    removeEventListener() {},
    setAttribute() {},
    querySelectorAll() { return []; },
    focus() {},
    ownerDocument: null,
  };
  return el;
}

function stubDocument(present) {
  const elements = new Map();
  const document = {
    querySelector(selector) {
      if (!elements.has(selector)) {
        const el = present.includes(selector) ? document.createElement() : null;
        elements.set(selector, el);
      }
      return elements.get(selector);
    },
    querySelectorAll() { return []; },
  };
  document.createElement = () => Object.assign(stubElement(), {ownerDocument: document});
  return document;
}

test('the history page loads transaction history without dashboard-only elements', async t => {
  // The history page markup: no #wallet-pending/#pending-entries and no other
  // dashboard sections, matching frontend/public/history.html.
  const historyPageElements = [
    '#session-status', '#sign-in', '#retry-session', '#wallet-content', '#sign-out',
    '#history-status', '#history-entries', '#history-more',
  ];
  const document = stubDocument(historyPageElements);
  globalThis.document = document;
  globalThis.window = {addEventListener() {}, location: {search: '?account=test-account'}};

  const calls = [];
  t.mock.method(globalThis, 'fetch', async url => {
    calls.push(String(url));
    if (url === '/api/auth/me') return Response.json({user: {}});
    if (url === '/api/wallet/enrollment') return Response.json({account_id: 'test-account'});
    if (url === '/api/wallet/test-account/history') {
      return Response.json({
        account: 'test-account',
        history: [{account: 'counterparty', amount: '5', timestamp: '1710000000', confirmed: 'true'}],
        next: '',
      });
    }
    throw new Error(`unexpected request: ${url}`);
  });

  // Importing the module runs page initialization, including checkSession().
  // Before the fix this threw while creating the pending view because the
  // history page has no #wallet-pending section.
  await import('../public/session.mjs');
  await new Promise(resolve => setTimeout(resolve, 50));

  assert.ok(calls.includes('/api/wallet/test-account/history'),
    `history request was not made; calls: ${calls.join(', ')}`);
  const list = document.querySelector('#history-entries');
  assert.equal(list.hidden, false, 'history list should be visible');
  assert.equal(list.children.length, 1, 'history entry should be rendered');
  assert.equal(document.querySelector('#history-status').textContent, '');
});