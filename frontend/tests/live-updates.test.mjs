import assert from 'node:assert/strict';
import test from 'node:test';
import {createLiveUpdates, parseLiveUpdate} from '../public/live-updates.mjs';

const funds = {id: 'wyrd_account', balance: '60', incoming: '0', total: '60'};
const snapshot = {type: 'snapshot', balance: funds, pending: []};

test('parses snapshot, balance, pending, and error messages', () => {
  assert.deepEqual(parseLiveUpdate(JSON.stringify(snapshot)), snapshot);
  assert.deepEqual(parseLiveUpdate({type: 'balance', balance: funds}), {type: 'balance', balance: funds});
  const pending = [{type: 'transfer', account: 'a', recipient: 'b', amount: '40', expires_at: '2026-12-09T19:00:00.000000000Z'}];
  const parsed = parseLiveUpdate({type: 'pending', pending});
  assert.deepEqual(parsed, {type: 'pending', pending: [{type: 'transfer', account: 'a', recipient: 'b',
    amount: '40', expiresAt: '2026-12-09T19:00:00.000000000Z'}]});
  const claim = parseLiveUpdate({type: 'pending', pending: [
    {type: 'claim', account: 'a', source_reference: 'b', amount: '40', expires_at: '2026-12-09T19:00:00Z'}]});
  assert.deepEqual(claim.pending, [{type: 'claim', account: 'a', source: 'b', amount: '40',
    expiresAt: '2026-12-09T19:00:00Z'}]);
  assert.deepEqual(parseLiveUpdate({type: 'error', message: 'wallet state is unavailable'}),
    {type: 'error', message: 'wallet state is unavailable'});
});

test('rejects malformed and unexpected messages', () => {
  for (const data of ['not json', '{"type":"other"}', null, 42, '[]',
    {type: 'snapshot', balance: funds},
    {type: 'balance', balance: {...funds, balance: '-1'}},
    {type: 'balance', balance: {...funds, incoming: 0}},
    {type: 'pending', pending: 'nope'},
    {type: 'pending', pending: [{type: 'transfer', account: 'a'}]},
    {type: 'error'}]) {
    assert.equal(parseLiveUpdate(data), null, JSON.stringify(data));
  }
});

class FakeSocket {
  static opened = [];
  constructor(url) {
    this.url = url;
    this.closed = false;
    FakeSocket.opened.push(this);
  }
  close() {
    this.closed = true;
  }
}

function harness(t, {impl = FakeSocket} = {}) {
  FakeSocket.opened = [];
  const timers = [];
  t.mock.method(globalThis, 'setTimeout', (fn, delay) => timers.push({fn, delay}));
  t.mock.method(globalThis, 'clearTimeout', () => {});
  const statuses = [];
  const messages = [];
  const updates = createLiveUpdates({impl, onMessage: message => messages.push(message),
    onStatus: state => statuses.push(state)});
  return {updates, timers, statuses, messages};
}

test('connects to /api/ws, reports state, and delivers parsed updates', t => {
  const {updates, statuses, messages} = harness(t);
  updates.start();
  assert.equal(FakeSocket.opened.length, 1);
  assert.equal(FakeSocket.opened[0].url, '/api/ws');
  const socket = FakeSocket.opened[0];
  socket.onopen();
  socket.onmessage({data: JSON.stringify({type: 'balance', balance: funds})});
  assert.deepEqual(statuses, ['connected']);
  assert.deepEqual(messages, [{type: 'balance', balance: funds}]);
  updates.stop();
});

test('reconnects with growing backoff and resets after a successful open', t => {
  const {updates, timers, statuses} = harness(t);
  updates.start();
  const first = FakeSocket.opened[0];
  first.onopen();
  first.onclose();
  assert.deepEqual(statuses, ['connected', 'reconnecting']);
  assert.equal(timers.length, 1);
  assert.equal(timers[0].delay, 1000);
  timers[0].fn();
  const second = FakeSocket.opened[1];
  second.onclose();
  assert.equal(timers[1].delay, 2000);
  timers[1].fn();
  const third = FakeSocket.opened[2];
  third.onopen();
  third.onclose();
  assert.equal(timers[2].delay, 1000);
  updates.stop();
});

test('stop closes the socket and prevents reconnects and stale deliveries', t => {
  const {updates, timers, messages} = harness(t);
  updates.start();
  const socket = FakeSocket.opened[0];
  socket.onopen();
  const deliver = socket.onmessage;
  updates.stop();
  assert.equal(socket.closed, true);
  assert.equal(socket.onclose, null);
  deliver({data: JSON.stringify(snapshot)});
  socket.onclose?.();
  assert.deepEqual(messages, []);
  assert.equal(timers.length, 0);
});

test('caps reconnect backoff', t => {
  const {updates, timers} = harness(t);
  updates.start();
  for (let i = 0; i < 10; i++) {
    FakeSocket.opened.at(-1).onclose();
    timers.at(-1).fn();
  }
  assert.equal(timers.at(-1).delay, 30000);
  updates.stop();
});

test('falls back gracefully when the browser has no WebSocket support', t => {
  const {updates, statuses} = harness(t, {impl: null});
  updates.start();
  assert.deepEqual(statuses, ['unavailable']);
  updates.stop();
});

test('retries when constructing the socket throws', t => {
  const attempts = [];
  const {updates, timers} = harness(t, {impl: function Throwing() {
    attempts.push(true);
    throw new Error('handshake failed');
  }});
  updates.start();
  assert.equal(timers.length, 1);
  timers[0].fn();
  assert.equal(attempts.length, 2);
  updates.stop();
});