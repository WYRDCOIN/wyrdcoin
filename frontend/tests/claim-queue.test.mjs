import assert from 'node:assert/strict';
import test from 'node:test';
import {createClaimQueue} from '../public/claim-queue.mjs';
import {readWalletUnlock, walletUnlockMs} from '../public/wallet-unlock.mjs';
import {claimFixtures} from './claim-fixture.mjs';

const account = claimFixtures[0].block.account;
const turn = () => new Promise(resolve => setImmediate(resolve));
const event = name => new Event(name, {cancelable: true});

function setup(t) {
  const elements = new Map();
  const get = id => {
    if (!elements.has(id)) elements.set(id, Object.assign(new EventTarget(), {value: '', hidden: true, focus() {}}));
    return elements.get(id);
  };
  const override = (name, value) => {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, {configurable: true, value});
    t.after(() => descriptor ? Object.defineProperty(globalThis, name, descriptor) : delete globalThis[name]);
  };
  t.mock.timers.enable({apis: ['setTimeout', 'Date']});
  const state = {index: 0, available: 2, messages: [], writes: [], reads: [], refreshed: [], workers: [], prompts: [], locks: []};
  override('isSecureContext', true);
  const storage = new Map();
  override('sessionStorage', {setItem: (k, v) => storage.set(k, v), getItem: k => storage.get(k), removeItem: k => storage.delete(k)});
  override('Worker', class {
    constructor(url) { this.signing = url.pathname.endsWith('/transfer-signing-worker.mjs'); state.workers.push(this); }
    postMessage(data) {
      if (this.signing) state.messages.push(data);
      const fixture = claimFixtures[state.index];
      let answer = this.signing ? fixture.signature : fixture.work;
      if (data.operation === 'unlock-session') {
        const deadline = Date.now() + walletUnlockMs;
        answer = {unlocked: true, deadline, record: data.persist ? {accountId: data.accountId, deadline, ciphertext: 'sealed'} : undefined};
      }
      if (data.operation === 'restore-session') answer = {unlocked: true, deadline: data.record.deadline};
      if (!this.signing && state.holdWork) return;
      queueMicrotask(() => this.onmessage({data: answer}));
    }
    terminate() { this.terminated = true; }
  });
  override('fetch', async (url, options) => {
    if (options.body) state.writes.push([url, JSON.parse(options.body)]);
    else state.reads.push(url);
    const {index, available} = state;
    const fixture = claimFixtures[index];
    if (url.endsWith('/enrollment')) return Response.json({account_id: account, encrypted_key: {version: 1}});
    if (url.endsWith('/wallet')) return Response.json({accounts: [{id: account, balance: index ? '40' : '0', incoming: '40', total: '40'}]});
    if (url.endsWith('/incoming')) return Response.json({account, next: '', incoming: index < available ? [{reference: fixture.block.link, amount: fixture.amount}] : []});
    if (url.endsWith('/prepare')) return Response.json({claim_id: `intent-${index}`, expires_at: new Date(Date.now() + 30_000).toISOString(),
      amount: fixture.amount, previous: fixture.block.previous, representative: fixture.block.representative,
      work_root: fixture.root, work_threshold: 'ffc0000000000000', block: fixture.block});
    if (url.endsWith('/claim')) {
      if (state.pendingPost) await state.pendingPost;
      if (state.uncertain) return Response.json({}, {status: 500});
      if (state.stale) return Response.json({}, {status: 409});
      state.index++;
      return Response.json({hash: fixture.hash});
    }
    assert.fail(`Unexpected URL ${url}`);
  });
  const queue = createClaimQueue({status: get('status'), stop: get('stop'),
    onLockChange: locked => state.locks.push(locked),
    async requestPassphrase(options) {
      state.prompts.push(options);
      return state.cancelPrompt ? null : 'local only';
    },
    beginOperation() {
      assert.equal(Boolean(state.busy), false);
      state.busy = true;
      return () => { state.busy = false; };
    },
    async refreshWallet(account, signal, checkHistory) {
      state.refreshed.push({account, checkHistory});
      signal.throwIfAborted();
      return state.index ? '40' : '0';
    },
  });
  queue.setAccount(account);
  return {queue, state, get, async unlock() {
    void queue.acceptPending();
    await turn();
  }};
}

test('one explicit unlock claims each source in order, even before confirmation', async t => {
  const {state, get, unlock} = setup(t);
  await unlock();
  assert.equal(state.index, 2);
  assert.deepEqual(state.messages.map(r => r.operation), ['unlock-session', 'session-claim', 'session-claim']);
  assert.equal(state.messages[2].review.balance, '40');
  assert.equal(state.writes.some(([, body]) => Object.hasOwn(body, 'passphrase')), false);
  assert.match(get('status').textContent, /Incoming transfers accepted: 2/);
  assert.equal(state.busy, false);
});

test('a wallet action reuses the local signer or unlocks once without sending passphrase to the backend', async t => {
  const {queue, state} = setup(t);
  const trigger = {isConnected: true, focus() {}};
  const signed = await queue.withWallet(trigger, async ({accountId: activeAccount, signer, signal}) => {
    assert.equal(activeAccount, account);
    signal.throwIfAborted();
    return signer.signRepresentativeChange({type: 'state'}, 'root', {accountId: activeAccount});
  }, {title: 'Unlock wallet to delegate', actionLabel: 'Delegate'});
  assert.equal(signed, claimFixtures[0].signature);
  assert.deepEqual(state.messages.map(message => message.operation), ['unlock-session', 'session-representative-change']);
  assert.equal(state.prompts.length, 1);
  assert.deepEqual(state.prompts[0], {title: 'Unlock wallet to delegate', action: 'Delegate'});
  assert.equal(state.reads.includes('/api/wallet/enrollment'), true);
  assert.equal(state.writes.some(([, body]) => Object.hasOwn(body, 'passphrase')), false);
  queue.reset();
});

test('automatic claiming is always armed but only runs while the wallet is unlocked', async t => {
  const {state} = setup(t);
  t.mock.timers.tick(60_000);
  await turn();
  assert.equal(state.messages.length, 0);
  assert.equal(state.reads.length, 0);
  assert.equal(state.writes.length, 0);
});

test('polling auto-claims with an active unlock and does not renew it', async t => {
  const {state, unlock} = setup(t);
  state.available = 0;
  await unlock();
  const beforePoll = state.reads.length;
  t.mock.timers.tick(14_999);
  await turn();
  assert.equal(state.reads.length, beforePoll);
  t.mock.timers.tick(1);
  await turn();
  assert.deepEqual(state.reads.slice(beforePoll), [`/api/wallet/${account}/incoming`]);
  state.available = 1;
  t.mock.timers.tick(15_000);
  await turn();
  assert.equal(state.index, 1);
  assert.equal(state.messages.filter(r => r.operation === 'unlock-session').length, 1);
  t.mock.timers.tick(walletUnlockMs - 30_000);
  state.available = 2;
  await turn();
  assert.equal(state.index, 1);
  assert.equal(state.workers[0].terminated, true);
});

for (const stop of ['stop', 'timeout', 'sign-out', 'account change']) {
  test(`${stop} terminates claim work before publication`, async t => {
    const {state, get, queue, unlock} = setup(t);
    state.holdWork = true;
    await unlock();
    assert.equal(state.workers.length, 2);
    if (stop === 'stop') get('stop').dispatchEvent(event('click'));
    if (stop === 'timeout') t.mock.timers.tick(walletUnlockMs);
    if (stop === 'sign-out') queue.reset();
    if (stop === 'account change') queue.setAccount('different-account');
    await turn();
    assert.equal(state.workers.every(worker => worker.terminated), true);
    assert.equal(readWalletUnlock(account), undefined);
    assert.equal(state.writes.length, 1);
    assert.equal(state.busy, false);
  });
}

test('reload restores the same unlock deadline and keeps automatic claiming armed', async t => {
  const {state, queue, unlock} = setup(t);
  state.available = 0;
  await unlock();
  const {deadline} = readWalletUnlock(account);
  assert.equal(deadline - Date.now(), walletUnlockMs);
  queue.reset(true); // pagehide detaches the worker, but keeps the sealed record.
  assert.equal(state.workers[0].terminated, true);
  t.mock.timers.tick(walletUnlockMs - 45_000);
  queue.setAccount(account);
  await queue.restoreUnlock();
  assert.equal(state.messages[1].operation, 'restore-session');
  assert.equal(state.messages[1].passphrase, undefined);
  assert.equal(state.prompts.length, 1);
  assert.equal(state.locks.at(-1), false);
  state.available = 1;
  t.mock.timers.tick(15_000);
  await turn();
  assert.equal(state.index, 1);
  t.mock.timers.tick(deadline - Date.now());
  assert.equal(Date.now(), deadline);
  assert.equal(state.locks.at(-1), true);
  assert.equal(readWalletUnlock(account), undefined);
});

test('restoring an unlock checks for incoming transfers immediately', async t => {
  const {state, queue, unlock} = setup(t);
  state.available = 0;
  await unlock();
  queue.reset(true);
  queue.setAccount(account);
  state.available = 1;
  await queue.restoreUnlock();
  t.mock.timers.tick(0);
  await turn();
  assert.equal(state.index, 1);
  assert.equal(state.prompts.length, 1);
});

test('the Lock button clears a saved unlock even while the queue is idle', async t => {
  const {state, get, unlock} = setup(t);
  state.available = 0;
  await unlock();
  assert.ok(readWalletUnlock(account));
  get('stop').dispatchEvent(event('click'));
  assert.equal(state.locks.at(-1), true);
  assert.equal(readWalletUnlock(account), undefined);
});

test('an idle unlock timeout clears the saved unlock', async t => {
  const {state, unlock} = setup(t);
  state.available = 0;
  await unlock();
  // The timer must remove the sealed record itself; an expired-but-saved
  // record would only be discarded lazily on the next read.
  const storageKey = 'wyrdcoin.wallet-unlock.v1';
  assert.ok(globalThis.sessionStorage.getItem(storageKey));
  t.mock.timers.tick(walletUnlockMs);
  await turn();
  assert.ok(globalThis.sessionStorage.getItem(storageKey) == null);
  assert.equal(state.locks.at(-1), true);
});

test('the accept action reuses an unlocked wallet without renewing its deadline', async t => {
  const {state, queue, unlock} = setup(t);
  state.available = 0;
  await unlock();
  const {deadline} = readWalletUnlock(account);
  queue.reset(true);
  t.mock.timers.tick(15_000);
  queue.setAccount(account);
  await queue.restoreUnlock();
  assert.equal(queue.borrowForSend('another account'), undefined);
  assert.ok(queue.borrowForSend(account));
  state.available = 2;
  await queue.acceptPending();
  assert.equal(state.index, 2);
  assert.equal(state.prompts.length, 1);
  assert.equal(state.reads.filter(path => path.endsWith('/enrollment')).length, 1);
  assert.deepEqual(state.messages.map(request => request.operation),
    ['unlock-session', 'restore-session', 'session-claim', 'session-claim']);
  assert.equal(readWalletUnlock(account).deadline, deadline);
  t.mock.timers.tick(deadline - Date.now());
  // The deadline lock aborts any in-flight poll; let its reconciliation
  // finish so the queue is idle before the next explicit accept.
  await turn();
  assert.equal(queue.borrowForSend(account), undefined);
  await queue.acceptPending();
  assert.equal(state.prompts.length, 2);
});

test('locking during a POST waits for refresh and stops the next claim', async t => {
  const {state, get, unlock} = setup(t);
  let resolve;
  state.pendingPost = new Promise(done => { resolve = done; });
  await unlock();
  assert.equal(state.writes.length, 2);
  get('stop').dispatchEvent(event('click'));
  assert.equal(state.busy, true);
  resolve();
  await turn();
  assert.equal(state.index, 1);
  assert.equal(state.writes.length, 2);
  assert.equal(state.refreshed.length, 1);
  assert.equal(state.busy, false);
});

test('an uncertain response locks and refreshes history without retrying', async t => {
  const {state, get, unlock} = setup(t);
  state.uncertain = true;
  await unlock();
  assert.equal(state.writes.length, 2);
  assert.deepEqual(state.refreshed, [{account, checkHistory: true}]);
  assert.match(get('status').textContent, /status is unknown/);
  t.mock.timers.tick(60_001);
  await turn();
  assert.equal(state.writes.length, 2);
});

for (const action of ['accept', 'cancel', 'stale', 'uncertain']) {
  test(`unlock-to-accept pending funds: ${action}`, async t => {
    const {queue, state} = setup(t);
    state.cancelPrompt = action === 'cancel';
    state.uncertain = action === 'uncertain';
    state.stale = action === 'stale';
    await queue.acceptPending();
    assert.equal(state.prompts.length, 1);
    assert.equal(state.prompts[0].action, 'Accept funds');
    assert.equal(state.index, action === 'accept' ? 2 : 0);
    const succeeded = action === 'accept';
    assert.equal(state.locks.at(-1), !succeeded);
    assert.equal(Boolean(readWalletUnlock(account)), succeeded);
    assert.equal(state.busy, false);
    if (action === 'cancel') assert.deepEqual(state.reads, []);
    else assert.ok(state.locks.includes(false));
    if (action === 'uncertain' || action === 'stale') {
      assert.equal(state.writes.length, 2);
      assert.deepEqual(state.refreshed, [{account, checkHistory: action === 'uncertain'}]);
    }
  });
}

test('send funding stops when its target is reached even with more incoming funds', async t => {
  const {queue, state} = setup(t);
  const signal = new AbortController().signal;
  const unlock = await queue.unlockForSend(account, {}, 'local only', signal);
  const result = await queue.claimForSend(account, signal, 40n);
  assert.deepEqual(result, {reached: true, balance: '40', previous: claimFixtures[0].hash});
  assert.equal(state.index, 1);
  assert.equal(state.busy, undefined); // The send owns the lease, not the queue.
  assert.equal(unlock.signal.aborted, false);
  assert.equal(readWalletUnlock(account), undefined);
  unlock.retain();
  assert.ok(readWalletUnlock(account));
  unlock.lock();
  assert.equal(readWalletUnlock(account), undefined);
});

test('post-send claims start from the accepted frontier, not a possibly older confirmed snapshot', async t => {
  const {queue, state} = setup(t);
  state.index = 1;
  const signal = new AbortController().signal;
  const unlock = await queue.unlockForSend(account, {}, 'local only', signal);
  await queue.afterSend(account, signal, {previous: claimFixtures[0].hash, balance: '40'});
  assert.equal(state.index, 2);
  assert.equal(state.reads.includes('/api/wallet'), false);
  assert.deepEqual(state.messages.map(request => request.operation), ['unlock-session', 'session-claim']);
  unlock.lock();
});
