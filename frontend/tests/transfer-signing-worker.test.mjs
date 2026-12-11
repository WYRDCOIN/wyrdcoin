import assert from 'node:assert/strict';
import test from 'node:test';
import {sealWalletKey} from '../public/wallet-key.mjs';
import {walletUnlockMs} from '../public/wallet-unlock.mjs';
import {getPublicKey, verify} from '../public/vendor/wallet-curve.mjs';
import {claimFixtures} from './claim-fixture.mjs';
import {block, hash, key, review} from './transfer-fixture.mjs';

test('worker unlocks encrypted backups locally and returns only a signature or a safe error code', async t => {
  const passphrase = 'synthetic signing passphrase';
  const encryptedKey = await sealWalletKey(key, passphrase, review.accountId);
  const wrongKey = await sealWalletKey(new Uint8Array(32), passphrase, review.accountId);
  const replies = [];
  let closed = 0;
  globalThis.self = {postMessage: value => replies.push(value), close: () => closed++};
  t.after(() => { delete globalThis.self; });
  await import('../public/transfer-signing-worker.mjs');
  const attempts = [
    [{}, null],
    [{passphrase: 'wrong passphrase'}, 'backup-unlock-failed'],
    [{encryptedKey: wrongKey}, 'key-mismatch'],
    [{encryptedKey: {...encryptedKey, salt: ''}}, 'invalid-backup'],
    [{encryptedKey: {...encryptedKey, version: 2}}, 'unsupported-backup'],
    [{review: {...review, amount: '1'}}, 'amount-mismatch'],
  ];
  for (const [changes, code] of attempts) {
    const request = {encryptedKey, passphrase, block, workRoot: block.previous, review, ...changes};
    await self.onmessage({data: request});
    const reply = replies.shift();
    if (code === null) {
      assert.match(reply, /^[0-9A-F]{128}$/);
      assert.equal(verify(Buffer.from(reply, 'hex'), Buffer.from(hash, 'hex'), getPublicKey(key)), true);
    } else {
      assert.deepEqual(reply, {error: code});
    }
    assert.equal(request.passphrase, '');
  }
  for (const claim of claimFixtures) {
    const request = {operation: 'claim', encryptedKey, passphrase, block: claim.block, workRoot: claim.root,
      review: {accountId: claim.block.account, reference: claim.block.link, previous: claim.block.previous,
        representative: claim.block.representative, amount: claim.amount, balance: claim.balance}};
    await self.onmessage({data: request});
    const reply = replies.shift();
    assert.match(reply, /^[0-9A-F]{128}$/);
    assert.equal(verify(Buffer.from(reply, 'hex'), Buffer.from(claim.hash, 'hex'), getPublicKey(key)), true);
    assert.equal(request.passphrase, '');
  }
  assert.equal(closed, attempts.length + claimFixtures.length);

  t.mock.timers.enable({apis: ['setTimeout', 'Date']});
  let storedKey;
  Object.defineProperty(globalThis, 'indexedDB', {configurable: true, value: {open: () => {
    const request = {result: {close() {}, transaction() {
      const transaction = {objectStore: () => ({get() {
        const read = {result: storedKey};
        queueMicrotask(() => {
          read.onsuccess();
          transaction.oncomplete();
        });
        return read;
      }, add(key) { storedKey = key; }})};
      return transaction;
    }}};
    queueMicrotask(() => request.onsuccess());
    return request;
  }}});
  t.after(() => { delete globalThis.indexedDB; });
  const unlock = {operation: 'unlock-session', accountId: review.accountId, encryptedKey, passphrase, persist: true};
  await self.onmessage({data: unlock});
  const {unlocked, deadline, record} = replies.shift();
  assert.equal(unlocked, true);
  assert.equal(deadline - Date.now(), walletUnlockMs);
  assert.equal(record.deadline, deadline);
  assert.match(record.ciphertext, /^[a-f0-9]{96}$/);
  assert.equal(storedKey.extractable, false);
  assert.equal(unlock.passphrase, '');
  const claim = claimFixtures[0];
  await self.onmessage({data: {operation: 'session-claim', block: claim.block, workRoot: claim.root,
    review: {accountId: claim.block.account, reference: claim.block.link, previous: claim.block.previous,
      representative: claim.block.representative, amount: claim.amount, balance: claim.balance}}});
  assert.equal(verify(Buffer.from(replies.shift(), 'hex'), Buffer.from(claim.hash, 'hex'), getPublicKey(key)), true);
  const transfer = {operation: 'session-transfer', block, workRoot: block.previous, review};
  await self.onmessage({data: transfer});
  assert.equal(verify(Buffer.from(replies.shift(), 'hex'), Buffer.from(hash, 'hex'), getPublicKey(key)), true);
  const representativeBlock = {type: 'state', subtype: 'change', account: review.accountId, previous: block.previous,
    representative: review.accountId, balance: review.balance, link: '0'.repeat(64)};
  const representativeReview = {accountId: review.accountId, frontier: block.previous, balance: review.balance,
    previousRepresentative: review.recipient, representative: review.accountId};
  await self.onmessage({data: {operation: 'session-representative-change', block: representativeBlock,
    workRoot: block.previous, review: representativeReview}});
  assert.match(replies.shift(), /^[0-9A-F]{128}$/);
  await self.onmessage({data: {...transfer, review: {...review, amount: '1'}}});
  assert.deepEqual(replies.shift(), {error: 'amount-mismatch'});
  assert.equal(closed, attempts.length + claimFixtures.length + 1);

  const restore = {operation: 'restore-session', accountId: review.accountId, record};
  await self.onmessage({data: {...restore, record: {...record, deadline: deadline - 1}}});
  assert.deepEqual(replies.shift(), {error: 'signing-failed'});
  await self.onmessage({data: {...restore, accountId: 'different account'}});
  assert.deepEqual(replies.shift(), {error: 'signing-failed'});
  t.mock.timers.tick(walletUnlockMs - 1);
  await self.onmessage({data: restore});
  assert.deepEqual(replies.shift(), {unlocked: true, deadline, record: undefined});
  await self.onmessage({data: transfer});
  assert.equal(verify(Buffer.from(replies.shift(), 'hex'), Buffer.from(hash, 'hex'), getPublicKey(key)), true);
  t.mock.timers.tick(1);
  await self.onmessage({data: restore});
  assert.deepEqual(replies.shift(), {error: 'signing-failed'});
});
