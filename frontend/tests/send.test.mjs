import assert from 'node:assert/strict';
import test from 'node:test';
import {copy} from '../public/copy.mjs';
import {createSendView} from '../public/send.mjs';
import {block, review, signature} from './transfer-fixture.mjs';

const preparePath = '/api/wallet/sender/transfer/prepare';
const workThreshold = 'ffc0000000000000';
const work = '00000000000001ab';
const hash = 'A1'.repeat(32);
// The send form takes WYRD values; 1 WYRD parses to the fixture's raw review.amount.
const draftAmount = '1';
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
  get('amount').value = draftAmount;
  return {
    get, view,
    get focused() { return focused; },
    prepare: () => get('form').submit({preventDefault() {}}),
    cancel: () => get('cancel').click(),
  };
}

function preparedResponse(expiresAt) {
  return Response.json({transfer_id: 'secret', expires_at: expiresAt, work_threshold: workThreshold});
}

test('does not prepare a transfer without a sender, recipient, or positive WYRD amount', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const {get, view, prepare} = sendFixture();
  for (const amount of ['', '0', '000', '-1', '+1', '1.0000000000000000000000000000001', '1e3', '1 00']) {
    get('amount').value = amount;
    await prepare();
    assert.match(get('amount-feedback').textContent, /positive/);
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
  const {get, prepare} = sendFixture({beginOperation() {
    if (locked) return;
    locked = true;
    return () => { locked = false; };
  }});
  await prepare();
  assert.equal(fetch.mock.callCount(), 0);
  locked = false;
  await prepare();
  assert.equal(fetch.mock.callCount(), 1);
  assert.equal(get('fields').disabled, false);
  assert.equal(locked, false);
});

test('updates field feedback and native validation on input, change, and reset without a request', t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const {get, view} = sendFixture();
  get('recipient').value = '  ';
  get('amount').value = '1.0000000000000000000000000000001';
  get('form').input();
  for (const name of ['recipient', 'amount']) {
    assert.equal(get(`${name}-feedback`).dataset.valid, 'false');
    assert.equal(get(name).validationMessage, get(`${name}-feedback`).textContent);
  }
  get('recipient').value = 'recipient';
  get('amount').value = '900719925474099312345678901234.5';
  get('form').change();
  assert.equal(get('recipient-feedback').textContent, 'Recipient entered.');
  assert.equal(get('amount-feedback').textContent, copy.amountValid);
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
  assert.equal(get('status').textContent, copy.insufficientFunds);
  assert.equal(get('recipient').value, 'recipient');
  assert.equal(get('fields').disabled, false);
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
    assert.equal(get('status').textContent, copy.unfundedSender);
  }
  for (const [status, message, expected] of [
    [404, 'account could not be found', copy.accountNotFound],
    [400, 'invalid recipient: Nano account address is invalid', copy.invalidRecipientAccountId],
    [400, 'amount must be a positive integer in raw Nano units', copy.amountHint],
    [400, 'unexpected service detail', copy.transferPrepareFailed],
  ]) {
    response = {status, message};
    await prepare();
    assert.equal(get('status').textContent, expected);
    assert.ok(!get('status').textContent.includes(message));
  }
});

test('does not prompt to authorize an already expired transfer', async t => {
  t.mock.method(globalThis, 'fetch', async () => preparedResponse('2000-01-01T00:00:00Z'));
  const {get, prepare} = sendFixture();
  await prepare();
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
  assert.equal(get('fields').disabled, true);
  view.reset();
  assert.equal(signal.aborted, true);
  release(preparedResponse(new Date(Date.now() + 300_000).toISOString()));
  await reset;
  assert.equal(get('fields').disabled, true);
  assert.equal(get('recipient').value, '');
  assert.equal(get('status').textContent, '');
});

function signingFixture(t, {
  template = block, lifetime = 300_000, backup = {version: 1},
  submit = () => assert.fail('Unexpected submit'), refreshBalance, claimQueue,
  spendable = review.balance, incoming, cancelPrompt = false, holdPrompt = false,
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
      assert.equal(options.method, 'POST');
      assert.deepEqual(JSON.parse(options.body), {recipient: review.recipient, amount: review.amount});
      return Response.json({transfer_id: 'secret', expires_at: new Date(Date.now() + lifetime).toISOString(), work_root: block.previous, work_threshold: workThreshold, block: template});
    }
    assert.equal(url, '/api/wallet/enrollment');
    assert.equal(options.method, undefined);
    assert.equal(options.body, undefined);
    assert.equal(options.cache, 'no-store');
    return Response.json({account_id: review.accountId, encrypted_key: backup});
  });
  const prompts = [], confirmations = [];
  const response = (value, signal) => {
    if (holdPrompt) return new Promise(resolve => signal.addEventListener('abort', () => resolve(null), {once: true}));
    return cancelPrompt ? null : value;
  };
  const fixture = sendFixture({refreshBalance, claimQueue, requestPassphrase(options, signal) {
    prompts.push(options);
    return response(passphrase, signal);
  }, requestConfirmation(options, signal) {
    confirmations.push(options);
    return response(true, signal);
  }});
  t.after(() => fixture.view.reset());
  fixture.view.setAccount(review.accountId, spendable, incoming);
  fixture.get('recipient').value = review.recipient;
  fixture.get('amount').value = draftAmount;
  return Object.assign(fixture, {calls, prompts, confirmations, passphrase, worker: () => worker, workWorker: () => workWorker});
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
  const {prepare, get, calls, passphrase} = fixture;
  const signing = prepare();
  await prepare(); // A second click while the first is pending must do nothing.
  const worker = await waitForWorker(fixture);
  assert.equal(calls.length, 2);
  assert.equal(fixture.prompts.length, 1);
  assert.equal(get('fields').disabled, true);
  assert.deepEqual(worker.request, {review, block, workRoot: block.previous, passphrase, encryptedKey: {version: 1}});
  assert.equal(fixture.workWorker(), undefined);
  worker.onmessage({data: signature});
  await Promise.resolve();
  const workWorker = fixture.workWorker();
  assert.equal(worker.terminated, true);
  assert.equal(get('status').textContent, 'Getting transfer ready…');
  assert.deepEqual(workWorker.request, {workRoot: block.previous, workThreshold});
  workWorker.onmessage({data: work});
  await Promise.resolve();
  assert.equal(workWorker.terminated, true);
  assert.equal(request.method, 'POST');
  assert.deepEqual(JSON.parse(request.body), {transfer_id: 'secret', signature, work});
  assert.equal(get('cancel').hidden, true);
  fixture.cancel();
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
  assert.equal(get('recipient').value, '');
  assert.equal(get('fields').disabled, false);

  // A subsequent send must use the refreshed balance, not the original one.
  get('recipient').value = review.recipient;
  get('amount').value = draftAmount;
  await prepare();
  assert.match(get('status').textContent, /amounts don’t match/);
  assert.equal(calls.length, 4);
});

async function finishLocalWork(fixture) {
  (await waitForWorker(fixture)).onmessage({data: signature});
  await Promise.resolve();
  fixture.workWorker().onmessage({data: work});
}

for (const [name, submit, message, mustReload] of [
  ['stale', () => Response.json({message: 'transfer intent is stale; account frontier changed'}, {status: 400}), copy.staleTransferIntent, true],
  ['expired', () => Response.json({message: 'transfer intent is invalid, expired, or already used'}, {status: 409}), copy.invalidTransferIntent, false],
  ['internal error', () => new Response(null, {status: 500}), copy.transferOutcomeUnknown, true],
  ['lost response', () => { throw new Error('connection dropped'); }, copy.transferOutcomeUnknown, true],
  ['missing reference', () => Response.json({}), copy.transferOutcomeUnknown, true],
]) {
  test(`discards the intent and never retries submission after ${name}`, async t => {
    const fixture = signingFixture(t, {submit, refreshBalance: () => assert.fail('Unexpected refresh')});
    const signing = fixture.prepare();
    await finishLocalWork(fixture);
    await signing;
    assert.equal(fixture.get('fields').disabled, mustReload);
    assert.equal(fixture.get('status').textContent, message);
    assert.equal(fixture.calls.length, 3);
  });
}

test('retains the accepted reference when refreshing the balance fails', async t => {
  const fixture = signingFixture(t, {
    submit: () => Response.json({hash}),
    refreshBalance: async () => { throw new Error('read failed'); },
  });
  const signing = fixture.prepare();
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
  const signing = fixture.prepare();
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
  const signing = fixture.prepare();
  await finishLocalWork(fixture);
  fixture.view.reset();
  assert.equal(signal.aborted, true);
  reply(Response.json({hash}));
  await signing;
  assert.equal(fixture.get('status').textContent, '');
  assert.equal(fixture.get('fields').disabled, true);
});

test('rejects a mismatched template before opening the dialog or fetching a backup', async t => {
  const {prepare, get, calls, prompts} = signingFixture(t, {template: {...block, balance: '0'}});
  await prepare();
  assert.equal(calls.length, 1);
  assert.equal(prompts.length, 0);
  assert.match(get('status').textContent, /amounts don’t match/);
});

test('allows retry after a wrong passphrase', async t => {
  const fixture = signingFixture(t);
  const signing = fixture.prepare();
  const worker = await waitForWorker(fixture);
  worker.onmessage({data: {error: 'backup-unlock-failed'}});
  await signing;
  assert.equal(worker.terminated, true);
  assert.equal(fixture.get('fields').disabled, false);
  assert.equal(fixture.get('status').textContent, copy.wrongPassphrase);
});

test('explains missing backups', async t => {
  const missing = signingFixture(t, {backup: null});
  await missing.prepare();
  assert.equal(missing.worker(), undefined);
  assert.match(missing.get('status').textContent, /No wallet backup/);
});

for (const [code, message] of [
  ['key-mismatch', copy.backupAccountMismatch],
  ['invalid-backup', copy.invalidBackup],
  ['unsupported-backup', copy.unsupportedBackup],
  ['raw exception with sensitive details', copy.unlockFailed],
]) {
  test(`explains safe recovery for signing error: ${code}`, async t => {
    const fixture = signingFixture(t);
    const signing = fixture.prepare();
    const worker = await waitForWorker(fixture);
    worker.onmessage({data: {error: code}});
    await signing;
    const status = fixture.get('status').textContent;
    assert.equal(status, message);
    assert.ok(!status.includes(code));
  });
}

for (const action of ['cancel', 'reset', 'expire', 'timeout']) {
  test(`locks a pending signing worker on ${action}`, async t => {
    const timed = action === 'expire' || action === 'timeout';
    if (timed) t.mock.timers.enable({apis: ['setTimeout', 'Date']});
    const fixture = signingFixture(t, {lifetime: action === 'expire' ? 500 : 300_000});
    const signing = fixture.prepare();
    const worker = await waitForWorker(fixture);
    if (action === 'cancel') fixture.cancel();
    if (action === 'reset') fixture.view.reset();
    if (timed) t.mock.timers.tick(action === 'expire' ? 500 : 60_000);
    assert.equal(worker.terminated, true);
    worker.onmessage({data: signature}); // Ignore a late result.
    await signing;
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
    const operation = fixture.prepare();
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
    assert.doesNotMatch(fixture.get('status').textContent, /Getting transfer ready|Sending…/);
    assert.equal(fixture.calls.length, 2);
  });
}

function reusableUnlock(t, {claimResult, alreadyUnlocked = false} = {}) {
  const events = [];
  const controller = new AbortController();
  const handle = {signal: controller.signal, lock: () => controller.abort(), retain: () => events.push('retain'), signer: {
    async signTransfer(template, root, details) {
      assert.deepEqual(template, block);
      assert.equal(root, block.previous);
      assert.deepEqual(details, review);
      events.push('sign');
      return signature;
    },
  }};
  const queue = {
    borrowForSend: account => alreadyUnlocked && account === review.accountId ? handle : undefined,
    async unlockForSend(account, backup, passphrase) {
      assert.equal(account, review.accountId);
      assert.equal(passphrase, 'synthetic passphrase');
      events.push('unlock');
      return handle;
    },
    async claimForSend(account, signal, target) {
      assert.equal(account, review.accountId);
      assert.equal(signal.aborted, false);
      assert.equal(target, BigInt(review.amount));
      events.push('fund');
      return claimResult;
    },
    async afterSend(account, signal, initial) {
      assert.equal(account, review.accountId);
      assert.equal(signal.aborted, false);
      assert.deepEqual(initial, {previous: hash, balance: block.balance});
      events.push('auto-claim');
    },
  };
  t.after(() => controller.abort());
  return {queue, events, lock: handle.lock, locked: () => controller.signal.aborted};
}

for (const outcome of ['accepted', 'stale', 'uncertain']) {
  test(`funded send with automatic claiming: ${outcome}`, async t => {
    const {queue, events, locked} = reusableUnlock(t);
    const fixture = signingFixture(t, {claimQueue: queue, incoming: '40',
      submit() {
        events.push('submit');
        if (outcome === 'stale') return Response.json({message: 'transfer intent is stale'}, {status: 400});
        if (outcome === 'uncertain') return new Response(null, {status: 500});
        return Response.json({hash});
      },
      async refreshBalance() { events.push('refresh'); return block.balance; },
    });
    const sending = fixture.prepare();
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(events, ['unlock', 'sign']);
    fixture.workWorker().onmessage({data: work});
    await sending;
    assert.deepEqual(events, outcome === 'accepted' ? ['unlock', 'sign', 'submit', 'refresh', 'auto-claim', 'retain'] : ['unlock', 'sign', 'submit']);
    assert.equal(locked(), outcome !== 'accepted');
  });
}

test('a regular send keeps the wallet unlocked and anchors automatic claims', async t => {
  const {queue, events, locked} = reusableUnlock(t);
  const fixture = signingFixture(t, {claimQueue: queue,
    submit() { events.push('submit'); return Response.json({hash}); },
    async refreshBalance() { events.push('refresh'); return block.balance; },
  });
  const sending = fixture.prepare();
  await new Promise(resolve => setImmediate(resolve));
  fixture.workWorker().onmessage({data: work});
  await sending;
  assert.deepEqual(events, ['unlock', 'sign', 'submit', 'refresh', 'auto-claim', 'retain']);
  assert.equal(locked(), false);
});

for (const action of ['send', 'fund and send', 'cancel', 'lock during review']) {
  test(`unlocked send never asks for a passphrase: ${action}`, async t => {
    const funded = action === 'fund and send';
    const {queue, events, lock, locked} = reusableUnlock(t, {alreadyUnlocked: true,
      claimResult: {reached: true, balance: review.balance, previous: block.previous}});
    const fixture = signingFixture(t, {claimQueue: queue,
      spendable: funded ? '0' : review.balance, incoming: funded ? review.balance : '0',
      cancelPrompt: action === 'cancel', holdPrompt: action === 'lock during review',
      submit() { events.push('submit'); return Response.json({hash}); },
      async refreshBalance() { return block.balance; },
    });
    const sending = fixture.prepare();
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(fixture.prompts, []);
    assert.equal(fixture.confirmations.length, 1);
    const [confirmation] = fixture.confirmations;
    assert.equal(confirmation.action, funded ? copy.acceptAndSend : copy.confirmAndSend);
    assert.ok(confirmation.description.includes(review.recipient));
    assert.ok(confirmation.description.includes(draftAmount));
    if (action === 'lock during review') lock();
    if (action === 'send' || funded) fixture.workWorker().onmessage({data: work});
    await sending;
    assert.equal(fixture.calls.includes('/api/wallet/enrollment'), false);
    assert.deepEqual(events, funded ? ['fund', 'sign', 'submit', 'auto-claim', 'retain'] :
      action === 'send' ? ['sign', 'submit', 'auto-claim', 'retain'] : []);
    assert.equal(locked(), action === 'lock during review');
  });
}

for (const action of ['send', 'cancel prompt', 'cancel while funding', 'uncertain claim', 'changed frontier']) {
  test(`one prompt authorizes accepting funds and sending the exact draft: ${action}`, async t => {
    t.mock.timers.enable({apis: ['setTimeout', 'Date']});
    const {queue, events, locked} = reusableUnlock(t, {claimResult: {
      reached: action !== 'uncertain claim', balance: '0', previous: action === 'changed frontier' ? hash : block.previous,
    }});
    const fixture = signingFixture(t, {claimQueue: queue, spendable: '0', incoming: review.balance,
      cancelPrompt: action === 'cancel prompt',
      submit() { events.push('submit'); return Response.json({hash}); },
      async refreshBalance() { events.push('refresh'); return events.includes('submit') ? block.balance : review.balance; },
    });
    const sending = fixture.prepare();
    assert.equal(fixture.prompts.length, 1);
    assert.equal(fixture.prompts[0].action, 'Accept funds and send');
    assert.ok(fixture.prompts[0].description.includes(review.recipient));
    assert.ok(fixture.prompts[0].description.includes(draftAmount));
    assert.deepEqual(fixture.calls, []);
    // The pending authorization must not pick up later edits to the form.
    fixture.get('recipient').value = 'changed recipient';
    fixture.get('amount').value = '1';
    if (action === 'cancel prompt') {
      await sending;
      assert.deepEqual(events, []);
      return;
    }
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(events, ['unlock', 'fund']);
    assert.deepEqual(fixture.calls, ['/api/wallet/enrollment']);
    if (action === 'uncertain claim') {
      await sending;
      assert.equal(locked(), true);
      return;
    }
    assert.equal(fixture.get('status').textContent, copy.waitingForClaimConfirmation);
    if (action === 'cancel while funding') fixture.cancel();
    t.mock.timers.tick(2_000);
    await new Promise(resolve => setImmediate(resolve));
    if (action !== 'send') {
      await sending;
      assert.equal(locked(), true);
      assert.equal(fixture.workWorker(), undefined);
      assert.equal(fixture.calls.includes(submitPath), false);
      return;
    }
    assert.deepEqual(fixture.calls, ['/api/wallet/enrollment', `${submitPath}/prepare`]);
    fixture.workWorker().onmessage({data: work});
    await sending;
    assert.deepEqual(events, ['unlock', 'fund', 'refresh', 'sign', 'submit', 'refresh', 'auto-claim', 'retain']);
    assert.equal(fixture.calls.filter(path => path.endsWith('/enrollment')).length, 1);
    assert.equal(fixture.prompts.length, 1);
    assert.equal(locked(), false);
  });
}

test('Send opens the passphrase dialog with the exact draft; cancel preserves it without submitting', async t => {
  const fixture = signingFixture(t, {cancelPrompt: true});
  fixture.get('recipient').value = ` ${review.recipient} `;
  await fixture.prepare();
  assert.equal(fixture.prompts.length, 1);
  assert.equal(fixture.prompts[0].action, 'Send');
  assert.ok(fixture.prompts[0].description.includes(review.recipient));
  assert.ok(fixture.prompts[0].description.includes(draftAmount));
  assert.deepEqual(fixture.calls, [`${submitPath}/prepare`]);
  assert.equal(fixture.get('amount').value, draftAmount);
  assert.equal(fixture.get('fields').disabled, false);
});

test('expiry closes the open passphrase prompt without fetching the backup or sending', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'Date']});
  const fixture = signingFixture(t, {lifetime: 500, holdPrompt: true});
  const sending = fixture.prepare();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(fixture.prompts.length, 1);
  t.mock.timers.tick(500);
  await sending;
  assert.deepEqual(fixture.calls, [`${submitPath}/prepare`]);
  assert.equal(fixture.get('fields').disabled, false);
  assert.equal(fixture.get('status').textContent, copy.transferExpired);
  assert.equal(fixture.focused, 'recipient');
});

test('insufficient total funds never prompt for a passphrase', async t => {
  const {queue, events} = reusableUnlock(t);
  const fixture = signingFixture(t, {claimQueue: queue, spendable: '0', incoming: (BigInt(review.amount) - 1n).toString()});
  await fixture.prepare();
  assert.equal(fixture.get('status').textContent, copy.insufficientFunds);
  assert.deepEqual(fixture.calls, []);
  assert.deepEqual(events, []);
});

test('send-link request ID is included only in that transfer submission', async t => {
  let request;
  const fixture = signingFixture(t, {
    submit(options) { request = options; return Response.json({hash}); },
    async refreshBalance() { return review.balance; },
  });
  assert.equal(fixture.view.applySendLink({
    recipient: review.recipient, amount: draftAmount, sendRequestId: 'req_123',
    recipientValid: true, amountValid: true,
  }), true);
  const worker = await waitForWorker(fixture);
  worker.onmessage({data: signature});
  await new Promise(resolve => setImmediate(resolve));
  const workWorker = fixture.workWorker();
  assert.ok(workWorker);
  workWorker.onmessage({data: work});
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(JSON.parse(request.body), {
    transfer_id: 'secret', signature, work, send_request_id: 'req_123',
  });
  fixture.view.reset();
});

test('applySendLink fills the form and starts the send only for a complete valid link', async t => {
  const fetch = t.mock.method(globalThis, 'fetch',
    async () => preparedResponse(new Date(Date.now() + 10_000).toISOString()));
  const {get, view} = sendFixture();
  view.setAccount('sender');
  assert.equal(view.applySendLink({
    recipient: 'recipient', amount: draftAmount, recipientValid: true, amountValid: true,
  }), true);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(get('recipient').value, 'recipient');
  assert.equal(get('amount').value, draftAmount);
  assert.equal(fetch.mock.callCount(), 1);
});

test('applySendLink keeps an incomplete link in the fields and asks for correction without a request', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const fixture = sendFixture();
  const {get, view} = fixture;
  view.setAccount('sender');
  assert.equal(view.applySendLink({
    recipient: 'recipient', amount: 'abc', recipientValid: true, amountValid: false,
  }), false);
  assert.equal(get('recipient').value, 'recipient');
  assert.equal(get('amount').value, 'abc');
  assert.equal(get('status').textContent, copy.sendLinkIncomplete);
  assert.equal(fixture.focused, 'recipient');
  assert.equal(fetch.mock.callCount(), 0);
});

test('applySendLink does nothing before the wallet account loads', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => assert.fail('Unexpected request'));
  const {get, view} = sendFixture();
  view.reset();
  assert.equal(view.applySendLink({
    recipient: 'recipient', amount: draftAmount, recipientValid: true, amountValid: true,
  }), false);
  assert.equal(get('recipient').value, '');
  assert.equal(fetch.mock.callCount(), 0);
});
