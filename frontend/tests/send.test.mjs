import assert from 'node:assert/strict';
import test from 'node:test';
import {createSendView} from '../public/send.mjs';
import {block, review, signature} from './transfer-fixture.mjs';

const preparePath = '/api/wallet/sender/transfer/prepare';
const workThreshold = 'ffc0000000000000';
const work = '000000000000041e';
const hash = 'A1'.repeat(32);
const submitPath = `/api/wallet/${review.accountId}/transfer`;

function sendFixture(options) {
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
  const view = createSendView({querySelector: selector => get(selector.slice('#send-'.length))}, options);
  view.setAccount('sender');
  get('recipient').value = 'recipient';
  get('amount').value = '900719925474099312345678901234';
  return {
    get, view,
    get focused() { return focused; },
    prepare: () => get('form').submit({preventDefault() {}}),
    sign: () => get('unlock-form').submit({preventDefault() {}}),
    cancel: () => get('cancel').click(),
  };
}

function preparedResponse(expiresAt) {
  return Response.json({transfer_id: 'secret', expires_at: expiresAt, work_threshold: workThreshold});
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

test('does not prepare while another wallet operation owns the page', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => preparedResponse(new Date(Date.now() + 10_000).toISOString()));
  let locked = true;
  const {get, prepare, cancel} = sendFixture({beginOperation() {
    if (locked) return;
    locked = true;
    return () => { locked = false; };
  }});
  await prepare();
  assert.equal(fetch.mock.callCount(), 0);
  locked = false;
  await prepare();
  assert.equal(fetch.mock.callCount(), 1);
  assert.equal(get('review').hidden, false);
  assert.equal(locked, true);
  cancel();
  assert.equal(locked, false);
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
  assert.match(get('status').textContent, /Not enough funds/);
  assert.equal(get('recipient').value, 'recipient');
  assert.equal(get('fields').disabled, false);
  assert.equal(get('review').hidden, true);
});

test('shows actionable validation errors without displaying backend details', async t => {
  let response;
  t.mock.method(globalThis, 'fetch', async () => Response.json({message: response.message}, {status: response.status}));
  const {get, prepare} = sendFixture();
  for (const message of [
    'get transfer account info: get Nano account info: Nano RPC error: Account not found',
    'the sending account has not received funds on this network',
  ]) {
    response = {status: 400, message};
    await prepare();
    assert.match(get('status').textContent, /no funds yet/);
  }
  for (const [status, message, expected] of [
    [404, 'account could not be found', /Check the account IDs/],
    [400, 'invalid recipient: Nano account address is invalid', /Invalid recipient account ID/],
    [400, 'amount must be a positive integer in raw Nano units', /positive whole-number amount in raw units/],
    [400, 'unexpected service detail', /Couldn’t prepare transfer/],
  ]) {
    response = {status, message};
    await prepare();
    assert.match(get('status').textContent, expected);
    assert.ok(!get('status').textContent.includes(message));
  }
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
  cancel();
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

function signingFixture(t, {
  template = block, lifetime = 300_000, backup = {version: 1},
  submit = () => assert.fail('Unexpected submit'), refreshBalance,
} = {}) {
  const passphrase = 'synthetic passphrase';
  const calls = [];
  let worker, workWorker;
  const setGlobal = (name, value) => {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, {configurable: true, value});
    t.after(() => descriptor ? Object.defineProperty(globalThis, name, descriptor) : delete globalThis[name]);
  };
  setGlobal('isSecureContext', true);
  setGlobal('Worker', class {
    constructor(url, options) {
      assert.equal(options.type, 'module');
      if (url.pathname.endsWith('/transfer-signing-worker.mjs')) worker = this;
      else {
        assert.match(url.pathname, /\/transfer-work-worker\.mjs$/);
        workWorker = this;
      }
    }
    postMessage(data) { this.request = data; }
    terminate() { this.terminated = true; }
  });
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.doesNotMatch(url + JSON.stringify(options), /synthetic passphrase/);
    calls.push(url);
    if (url === submitPath) return submit(options);
    if (url === `${submitPath}/prepare`) {
      return Response.json({transfer_id: 'secret', expires_at: new Date(Date.now() + lifetime).toISOString(), work_root: block.previous, work_threshold: workThreshold, block: template});
    }
    assert.equal(url, '/api/wallet/enrollment');
    assert.equal(options.method, undefined);
    assert.equal(options.body, undefined);
    assert.equal(options.cache, 'no-store');
    return Response.json({account_id: review.accountId, encrypted_key: backup});
  });
  const fixture = sendFixture({refreshBalance});
  t.after(() => fixture.view.reset());
  fixture.view.setAccount(review.accountId, review.balance);
  fixture.get('recipient').value = review.recipient;
  fixture.get('amount').value = review.amount;
  const sign = () => {
    fixture.get('passphrase').value = passphrase;
    return fixture.sign();
  };
  return {...fixture, sign, confirm: fixture.sign, calls, passphrase, worker: () => worker, workWorker: () => workWorker};
}

async function waitForWorker(fixture) {
  await new Promise(resolve => setImmediate(resolve));
  const worker = fixture.worker();
  assert.ok(worker);
  return worker;
}

test('confirms once, submits only the signed fields, and refreshes the balance after acceptance', async t => {
  let request, accept, finishRefresh;
  const fixture = signingFixture(t, {
    submit(options) {
      request = options;
      return new Promise(resolve => { accept = resolve; });
    },
    refreshBalance(sender, signal) {
      assert.equal(sender, review.accountId);
      assert.equal(signal.aborted, false);
      return new Promise(resolve => { finishRefresh = resolve; });
    },
  });
  const {prepare, get, sign, calls, passphrase} = fixture;
  await prepare();
  assert.equal(calls.length, 1);
  const signing = sign();
  await fixture.confirm(); // A second confirm while the first is pending must do nothing.
  assert.equal(calls.length, 2);
  assert.equal(get('passphrase').value, '');
  assert.equal(get('unlock-fields').disabled, true);
  const worker = await waitForWorker(fixture);
  assert.deepEqual(worker.request, {review, block, workRoot: block.previous, passphrase, encryptedKey: {version: 1}});
  assert.equal(fixture.workWorker(), undefined);
  worker.onmessage({data: signature});
  await Promise.resolve();
  const workWorker = fixture.workWorker();
  assert.equal(worker.terminated, true);
  assert.equal(get('unlock-form').hidden, true);
  assert.equal(get('status').textContent, 'Getting transfer ready…');
  assert.deepEqual(workWorker.request, {workRoot: block.previous, workThreshold});
  workWorker.onmessage({data: work});
  await Promise.resolve();
  assert.equal(workWorker.terminated, true);
  assert.equal(request.method, 'POST');
  assert.deepEqual(JSON.parse(request.body), {transfer_id: 'secret', signature, work});
  assert.equal(get('cancel').hidden, true);
  fixture.cancel();
  await fixture.confirm();
  await prepare();
  assert.equal(request.signal.aborted, false);
  assert.equal(calls.length, 3);
  accept(Response.json({hash}));
  await new Promise(resolve => setImmediate(resolve));
  assert.match(get('status').textContent, /Refreshing balance/);
  assert.equal(get('fields').disabled, true);
  finishRefresh(block.balance);
  await signing;
  assert.match(get('status').textContent, new RegExp(`Transfer accepted.*${hash}`));
  assert.equal(get('review').hidden, true);
  assert.equal(get('recipient').value, '');
  assert.equal(get('passphrase').value, '');
  assert.equal(get('fields').disabled, false);

  // A subsequent review must use the refreshed balance, not the original one.
  get('recipient').value = review.recipient;
  get('amount').value = review.amount;
  await prepare();
  await sign();
  assert.match(get('status').textContent, /amounts don’t match/);
  assert.equal(calls.length, 4);
});

async function finishLocalWork(fixture) {
  (await waitForWorker(fixture)).onmessage({data: signature});
  await Promise.resolve();
  fixture.workWorker().onmessage({data: work});
}

for (const [name, submit, message, mustReload] of [
  ['stale', () => Response.json({message: 'transfer intent is stale; account frontier changed'}, {status: 400}), /Reload and review a new transfer/, true],
  ['expired', () => Response.json({message: 'transfer intent is invalid, expired, or already used'}, {status: 409}), /expired.*Review a new one/, false],
  ['internal error', () => new Response(null, {status: 500}), /check your balance and transaction history/, true],
  ['lost response', () => { throw new Error('connection dropped'); }, /check your balance and transaction history/, true],
  ['missing reference', () => Response.json({}), /check your balance and transaction history/, true],
]) {
  test(`discards the intent and never retries submission after ${name}`, async t => {
    const fixture = signingFixture(t, {submit, refreshBalance: () => assert.fail('Unexpected refresh')});
    await fixture.prepare();
    const signing = fixture.sign();
    await finishLocalWork(fixture);
    await signing;
    assert.equal(fixture.get('review').hidden, true);
    assert.equal(fixture.get('fields').disabled, mustReload);
    assert.match(fixture.get('status').textContent, message);
    await fixture.sign();
    assert.equal(fixture.calls.length, 3);
    await fixture.prepare();
    assert.equal(fixture.calls.length, mustReload ? 3 : 4);
    if (!mustReload) assert.equal(fixture.calls.at(-1), `${submitPath}/prepare`);
  });
}

test('retains the accepted reference when refreshing the balance fails', async t => {
  const fixture = signingFixture(t, {
    submit: () => Response.json({hash}),
    refreshBalance: async () => { throw new Error('read failed'); },
  });
  await fixture.prepare();
  const signing = fixture.sign();
  await finishLocalWork(fixture);
  await signing;
  assert.match(fixture.get('status').textContent, new RegExp(`${hash}.*Reload your wallet`));
  assert.equal(fixture.get('fields').disabled, true);
  assert.equal(fixture.calls.length, 3);
});

test('expiry after submission starts does not cancel or hide the result', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'Date']});
  let reply;
  const fixture = signingFixture(t, {
    lifetime: 500,
    submit: options => new Promise(resolve => { reply = () => {
      assert.equal(options.signal.aborted, false);
      resolve(Response.json({hash}));
    }; }),
    refreshBalance: async () => block.balance,
  });
  await fixture.prepare();
  const signing = fixture.sign();
  await finishLocalWork(fixture);
  t.mock.timers.tick(500);
  assert.equal(fixture.get('status').textContent, 'Sending…');
  reply();
  await signing;
  assert.match(fixture.get('status').textContent, /Transfer accepted/);
});

test('reset ignores a late submit success and never refreshes the old account', async t => {
  let reply, signal;
  const fixture = signingFixture(t, {
    submit: options => {
      signal = options.signal;
      return new Promise(resolve => { reply = resolve; });
    },
    refreshBalance: () => assert.fail('Unexpected refresh'),
  });
  await fixture.prepare();
  const signing = fixture.sign();
  await finishLocalWork(fixture);
  fixture.view.reset();
  assert.equal(signal.aborted, true);
  reply(Response.json({hash}));
  await signing;
  assert.equal(fixture.get('status').textContent, '');
  assert.equal(fixture.get('fields').disabled, true);
});

test('rejects a mismatched template before fetching a backup; clears the passphrase', async t => {
  const {prepare, get, sign, calls} = signingFixture(t, {template: {...block, balance: '0'}});
  await prepare();
  await sign();
  assert.equal(calls.length, 1);
  assert.equal(get('passphrase').value, '');
  assert.equal(get('review').hidden, true);
  assert.match(get('status').textContent, /amounts don’t match/);
});

test('allows retry after a wrong passphrase', async t => {
  const fixture = signingFixture(t);
  await fixture.prepare();
  const signing = fixture.sign();
  const worker = await waitForWorker(fixture);
  worker.onmessage({data: {error: 'backup-unlock-failed'}});
  await signing;
  assert.equal(worker.terminated, true);
  assert.equal(fixture.get('unlock-fields').disabled, false);
  assert.match(fixture.get('status').textContent, /Check your passphrase/);
});

test('explains missing backups', async t => {
  const missing = signingFixture(t, {backup: null});
  await missing.prepare();
  await missing.sign();
  assert.equal(missing.worker(), undefined);
  assert.match(missing.get('status').textContent, /No wallet backup/);
});

for (const [code, message] of [
  ['key-mismatch', /Backup belongs to another account/],
  ['invalid-backup', /backup is unreadable/],
  ['unsupported-backup', /Reload to get the latest wallet version/],
  ['raw exception with sensitive details', /Try again or reload/],
]) {
  test(`explains safe recovery for signing error: ${code}`, async t => {
    const fixture = signingFixture(t);
    await fixture.prepare();
    const signing = fixture.sign();
    const worker = await waitForWorker(fixture);
    worker.onmessage({data: {error: code}});
    await signing;
    const status = fixture.get('status').textContent;
    assert.match(status, message);
    assert.ok(!status.includes(code));
  });
}

for (const action of ['cancel', 'reset', 'expire', 'timeout']) {
  test(`locks a pending signing worker on ${action}`, async t => {
    const timed = action === 'expire' || action === 'timeout';
    if (timed) t.mock.timers.enable({apis: ['setTimeout', 'Date']});
    const fixture = signingFixture(t, {lifetime: action === 'expire' ? 500 : 300_000});
    await fixture.prepare();
    const signing = fixture.sign();
    const worker = await waitForWorker(fixture);
    if (action === 'cancel') fixture.cancel();
    if (action === 'reset') fixture.view.reset();
    if (timed) t.mock.timers.tick(action === 'expire' ? 500 : 60_000);
    assert.equal(worker.terminated, true);
    worker.onmessage({data: signature}); // Ignore a late result.
    await signing;
    assert.equal(fixture.get('passphrase').value, '');
    assert.equal(fixture.get('review').hidden, action !== 'timeout');
    assert.equal(fixture.workWorker(), undefined);
    assert.doesNotMatch(fixture.get('status').textContent, /Unlocking wallet|Getting transfer ready|Sending/);
    assert.equal(fixture.calls.length, 2);
  });
}

for (const action of ['cancel', 'reset', 'expire', 'late result', 'invalid result']) {
  test(`discards work on ${action} without submitting`, async t => {
    const timed = action === 'expire' || action === 'late result';
    if (timed) t.mock.timers.enable({apis: ['setTimeout', 'Date']});
    const fixture = signingFixture(t, {lifetime: timed ? 90_000 : 300_000});
    await fixture.prepare();
    const operation = fixture.sign();
    const signer = await waitForWorker(fixture);
    signer.onmessage({data: signature});
    await Promise.resolve();
    const worker = fixture.workWorker();
    if (timed) {
      t.mock.timers.tick(60_000);
      assert.equal(worker.terminated, undefined); // Signing timeout does not limit work.
    }
    if (action === 'cancel') fixture.cancel();
    if (action === 'reset') fixture.view.reset();
    if (action === 'expire') t.mock.timers.tick(30_000);
    if (action === 'late result') t.mock.timers.setTime(Date.now() + 30_000);
    if (['cancel', 'reset', 'expire'].includes(action)) assert.equal(worker.terminated, true);
    worker.onmessage({data: action === 'invalid result' ? '0000000000000000' : work});
    await operation;
    assert.equal(worker.terminated, true);
    assert.equal(fixture.get('review').hidden, true);
    assert.doesNotMatch(fixture.get('status').textContent, /Getting transfer ready|Sending…/);
    assert.equal(fixture.calls.length, 2);
  });
}
