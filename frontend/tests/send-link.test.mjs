import assert from 'node:assert/strict';
import test from 'node:test';
import {parseSendLink, stripSendLinkParams, takeSendLink} from '../public/send-link.mjs';

const recipient = 'wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3';

test('parseSendLink ignores URLs without send link parameters', () => {
  for (const search of ['', '?', '?account=abc', '?to=', '?to=&amount=']) {
    assert.equal(parseSendLink(search), null, search);
  }
  assert.equal(parseSendLink(undefined), null);
});

test('parseSendLink accepts a complete link and trims surrounding whitespace', () => {
  const link = parseSendLink(`?to=${encodeURIComponent(recipient)}&amount=1.5`);
  assert.deepEqual(link, {
    recipient,
    amount: '1.5',
    sendRequestId: '',
    recipientValid: true,
    amountValid: true,
  });
  const padded = parseSendLink(`?to=%20${encodeURIComponent(recipient)}%20&amount=%202%20`);
  assert.equal(padded.recipient, recipient);
  assert.equal(padded.amount, '2');
  assert.equal(padded.recipientValid, true);
  assert.equal(padded.amountValid, true);
});

test('parseSendLink normalizes uppercase account IDs to the canonical case', () => {
  const link = parseSendLink(`?to=${recipient.toUpperCase()}&amount=1`);
  assert.equal(link.recipient, recipient);
  assert.equal(link.recipientValid, true);
});

test('parseSendLink flags invalid or missing recipients and amounts without throwing', () => {
  const cases = [
    [`?to=not-an-account&amount=1`, {recipientValid: false, amountValid: true}],
    [`?to=${recipient}&amount=0`, {recipientValid: true, amountValid: false}],
    [`?to=${recipient}&amount=-1`, {recipientValid: true, amountValid: false}],
    [`?to=${recipient}&amount=1.0000000000000000000000000000001`, {recipientValid: true, amountValid: false}],
    [`?to=${recipient}`, {recipientValid: true, amountValid: false}],
    [`?amount=1`, {recipientValid: false, amountValid: true}],
  ];
  for (const [search, expected] of cases) {
    const link = parseSendLink(search);
    assert.ok(link, search);
    for (const [key, value] of Object.entries(expected)) {
      assert.equal(link[key], value, `${search}: ${key}`);
    }
  }
});

test('parseSendLink accepts an optional send request ID', () => {
  const link = parseSendLink(`?to=${recipient}&amount=1&send_request_id=req_123`);
  assert.equal(link.sendRequestId, 'req_123');
  assert.equal(link.recipientValid, true);
  assert.equal(link.amountValid, true);
});

test('stripSendLinkParams removes only the send link parameters', () => {
  assert.equal(stripSendLinkParams(`?account=abc&to=${recipient}&amount=1`), 'account=abc');
  assert.equal(stripSendLinkParams(`?to=${recipient}&amount=1&send_request_id=req_1`), '');
  assert.equal(stripSendLinkParams('?account=abc'), 'account=abc');
});

test('takeSendLink reads the link once and strips it from the address bar', t => {
  const replaced = [];
  globalThis.window = {
    location: {
      pathname: '/',
      search: `?account=abc&to=${recipient}&amount=1&to=${recipient}`,
      hash: '#send',
    },
  };
  globalThis.history = {
    state: null,
    replaceState(state, unused, url) { replaced.push([state, url]); },
  };
  t.after(() => {
    delete globalThis.window;
    delete globalThis.history;
  });
  const link = takeSendLink();
  assert.deepEqual(link, {
    recipient,
    amount: '1',
    sendRequestId: '',
    recipientValid: true,
    amountValid: true,
  });
  assert.deepEqual(replaced, [[null, '/?account=abc#send']]);
});

test('takeSendLink leaves the address bar alone without a send link', t => {
  let replaced = 0;
  globalThis.window = {location: {pathname: '/', search: '?account=abc', hash: ''}};
  globalThis.history = {state: null, replaceState() { replaced += 1; }};
  t.after(() => {
    delete globalThis.window;
    delete globalThis.history;
  });
  assert.equal(takeSendLink(), null);
  assert.equal(replaced, 0);
});

test('takeSendLink tolerates a page without history support', t => {
  globalThis.window = {location: {pathname: '/', search: `?to=${recipient}&amount=1`, hash: ''}};
  delete globalThis.history;
  t.after(() => { delete globalThis.window; });
  const link = takeSendLink();
  assert.equal(link?.recipient, recipient);
  assert.equal(link?.amountValid, true);
});