import assert from 'node:assert/strict';
import test from 'node:test';
import {createSendView} from '../public/send.mjs';

const preparePath = '/api/wallet/sender/transfer/prepare';

function sendFixture() {
  const elements = new Map();
  let focused;
  function get(id) {
    if (!elements.has(id)) elements.set(id, {
      value: '',
      defaultValue: '',
      dataset: {},
      textContent: '',
      addEventListener(type, handler) { this[type] = handler; },
      setCustomValidity(message) { this.validationMessage = message; },
      focus() { focused = id; },
    });
    return elements.get(id);
  }
  get('form').reset = function () {
    this.onReset();
    get('recipient').value = get('amount').value = '';
  };
  get('form').reportValidity = () => false;
  get('form').addEventListener = function (type, handler) {
    this[type === 'reset' ? 'onReset' : type] = handler;
  };
  const view = createSendView({querySelector: selector => get(selector.slice('#send-'.length))});
  view.setAccount('sender');
  get('recipient').value = 'recipient';
  get('amount').value = '900719925474099312345678901234';
  return {
    get, view,
    get focused() { return focused; },
    prepare: () => get('form').submit({preventDefault() {}}),
    cancel: () => get('cancel').click(),
  };
}

function preparedResponse(expiresAt) {
  return Response.json({transfer_id: 'secret', expires_at: expiresAt});
}

test('does not prepare a transfer without a sender, recipient, or positive integer amount', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const {get, view, prepare} = sendFixture();
  for (const amount of ['', '0', '000', '-1', '+1', '1.5', '1e3', '1 00']) {
    get('amount').value = amount;
    await prepare();
    assert.match(get('amount-feedback').textContent, /positive whole-number amount/);
  }
  get('recipient').value = '  ';
  get('amount').value = '1';
  await prepare();
  assert.match(get('recipient-feedback').textContent, /Enter a recipient/);
  view.reset();
  assert.equal(get('fields').disabled, true);
  await prepare();
  assert.equal(fetch.mock.callCount(), 0);
});

test('updates field feedback and native validation on input, change, and reset without a request', t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const {get, view} = sendFixture();
  get('recipient').value = '  ';
  get('amount').value = '1.5';
  get('form').input();
  for (const name of ['recipient', 'amount']) {
    assert.equal(get(`${name}-feedback`).dataset.valid, 'false');
    assert.equal(get(name).validationMessage, get(`${name}-feedback`).textContent);
  }
  get('recipient').value = 'recipient';
  get('amount').value = '900719925474099312345678901234';
  get('form').change();
  assert.equal(get('recipient-feedback').textContent, 'Recipient entered.');
  assert.equal(get('amount-feedback').textContent, 'Amount format is valid.');
  for (const name of ['recipient', 'amount']) {
    assert.equal(get(`${name}-feedback`).dataset.valid, 'true');
    assert.equal(get(name).validationMessage, '');
  }
  view.reset();
  for (const name of ['recipient', 'amount']) {
    assert.equal(get(`${name}-feedback`).dataset.valid, 'false');
    assert.equal(get(name).validationMessage, '');
    assert.match(get(`${name}-feedback`).textContent, /^Enter /);
  }
  assert.equal(fetch.mock.callCount(), 0);
});

test('shows backend validation errors and preserves the draft for retry', async t => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({message: 'insufficient balance'}, {status: 400}));
  const {get, prepare} = sendFixture();
  await prepare();
  assert.equal(get('status').textContent, 'insufficient balance');
  assert.equal(get('recipient').value, 'recipient');
  assert.equal(get('fields').disabled, false);
  assert.equal(get('review').hidden, true);
});

test('reviews the exact amount and expiry; cancel discards the review without submitting', async t => {
  const expiry = new Date(Date.now() + 300_000).toISOString();
  const fetch = t.mock.method(globalThis, 'fetch', async () => preparedResponse(expiry));
  const fixture = sendFixture();
  const {get, prepare, cancel} = fixture;
  get('recipient').value = ' recipient ';
  await prepare();
  const [url, options] = fetch.mock.calls[0].arguments;
  assert.equal(url, preparePath);
  assert.equal(options.method, 'POST');
  assert.deepEqual(JSON.parse(options.body), {recipient: 'recipient', amount: '900719925474099312345678901234'});
  assert.equal(get('review').hidden, false);
  assert.equal(get('review-recipient').textContent, 'recipient');
  assert.equal(get('review-amount').textContent, '900719925474099312345678901234');
  assert.equal(get('review-expiry').textContent, expiry);
  assert.equal(fixture.focused, 'review-heading');
  await prepare();
  cancel();
  assert.equal(get('review').hidden, true);
  assert.equal(get('review-recipient').textContent, '');
  assert.equal(get('review-amount').textContent, '');
  assert.equal(get('review-expiry').textContent, '');
  assert.equal(get('fields').disabled, false);
  assert.equal(fixture.focused, 'recipient');
  assert.equal(fetch.mock.callCount(), 1);
  await prepare();
  assert.equal(fetch.mock.calls[1].arguments[0], preparePath);
});

test('does not review an already expired transfer', async t => {
  t.mock.method(globalThis, 'fetch', async () => preparedResponse('2000-01-01T00:00:00Z'));
  const {get, prepare} = sendFixture();
  await prepare();
  assert.equal(get('review').hidden, true);
  assert.match(get('status').textContent, /expired/);
  assert.equal(get('fields').disabled, false);
});

test('cancel and reset ignore a pending response, even if it arrives after abort', async t => {
  let release, signal;
  const fetch = t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(url, preparePath);
    signal = options.signal;
    return new Promise(resolve => { release = resolve; });
  });
  const {get, view, prepare, cancel} = sendFixture();
  const canceled = prepare();
  assert.equal(get('fields').disabled, true);
  await prepare();
  assert.equal(fetch.mock.callCount(), 1);
  cancel();
  assert.equal(signal.aborted, true);
  const releaseCanceled = release;

  const reset = prepare();
  releaseCanceled(preparedResponse(new Date(Date.now() + 300_000).toISOString()));
  await canceled;
  assert.equal(get('review').hidden, true);
  assert.equal(get('fields').disabled, true);
  view.reset();
  assert.equal(signal.aborted, true);
  release(preparedResponse(new Date(Date.now() + 300_000).toISOString()));
  await reset;
  assert.equal(get('review').hidden, true);
  assert.equal(get('fields').disabled, true);
  assert.equal(get('recipient').value, '');
  assert.equal(get('status').textContent, '');
});
