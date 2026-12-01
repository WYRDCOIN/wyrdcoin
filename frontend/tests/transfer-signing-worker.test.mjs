import assert from 'node:assert/strict';
import test from 'node:test';
import {sealWalletKey} from '../public/wallet-key.mjs';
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
  const unlock = {operation: 'unlock-session', accountId: review.accountId, encryptedKey, passphrase};
  await self.onmessage({data: unlock});
  assert.deepEqual(replies.shift(), {unlocked: true});
  assert.equal(unlock.passphrase, '');
  const claim = claimFixtures[0];
  await self.onmessage({data: {operation: 'session-claim', block: claim.block, workRoot: claim.root,
    review: {accountId: claim.block.account, reference: claim.block.link, previous: claim.block.previous,
      representative: claim.block.representative, amount: claim.amount, balance: claim.balance}}});
  assert.equal(verify(Buffer.from(replies.shift(), 'hex'), Buffer.from(claim.hash, 'hex'), getPublicKey(key)), true);
  const transfer = {operation: 'session-transfer', block, workRoot: block.previous, review};
  await self.onmessage({data: transfer});
  assert.equal(verify(Buffer.from(replies.shift(), 'hex'), Buffer.from(hash, 'hex'), getPublicKey(key)), true);
  await self.onmessage({data: {...transfer, review: {...review, amount: '1'}}});
  assert.deepEqual(replies.shift(), {error: 'amount-mismatch'});
  assert.equal(closed, attempts.length + claimFixtures.length + 1);
});
