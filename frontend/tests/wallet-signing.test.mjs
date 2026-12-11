import assert from 'node:assert/strict';
import test from 'node:test';
import {blake2b, getPublicKey, verify} from '../public/vendor/wallet-curve.mjs';
import {deriveAccountId, generateSigningKey, signEnrollmentChallenge, signReviewedRepresentativeChange, signReviewedTransfer, validateRepresentativeChangeTemplate} from '../public/wallet-signing.mjs';
import {block, review, key, hash, signature} from './transfer-fixture.mjs';

const fromHex = hex => new Uint8Array(Buffer.from(hex, 'hex'));
// Public values from the bundled dev node's --key_expand for the synthetic key.
const publicKey = fromHex('F65333FA6303B6A23DEFD7DE2AF8AA461CB047CCBF12D4EDD29EF3B1EBA6706B');
const accountId = 'wyrd_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs';

test('derives the same public key and account ID as the bundled node', () => {
  assert.deepEqual(getPublicKey(key), publicKey);
  assert.equal(deriveAccountId(key), accountId);
});

test('verifies the bundled dev genesis block signature', () => {
  const genesisHash = fromHex('BDDE75CBFB1D2ED9503F2D2C3F55C917357B4DB42139928AEEB4F71F32A54622');
  const genesisPublicKey = fromHex('C321440A4F16B0DE353CCF0F92E2039C4BDCF3740A7E170910BA4FF02697AF10');
  const genesisSignature = fromHex('C3A23A98115D3D3068274D654EA2467ADFF514F27FD36D21001C4C62579FCC1C848782B3D50EE176A26D007697CBABD88A07BE2FBAA5684786B2AA8D9A2E8301');
  assert.equal(verify(genesisSignature, genesisHash, genesisPublicKey), true);
});

test('generates distinct keys using browser randomness', () => {
  const first = generateSigningKey();
  const second = generateSigningKey();
  assert.equal(first.length, 32);
  assert.notDeepEqual(first, second);
  assert.notEqual(deriveAccountId(first), deriveAccountId(second));
});

test('enrollment proof is bound to its domain, challenge and public key', () => {
  const challenge = new Uint8Array(32).fill(0x42);
  const message = Buffer.concat([Buffer.from('wyrdcoin:wallet-enrollment:v1\0'), challenge]);
  const proof = signEnrollmentChallenge(key, challenge);
  assert.equal(proof.length, 64);
  assert.equal(verify(proof, message, publicKey), true);
  assert.equal(verify(proof, challenge, publicKey), false);
  assert.equal(verify(proof, message, getPublicKey(new Uint8Array(32))), false);
  message[message.length - 1] ^= 1;
  assert.equal(verify(proof, message, publicKey), false);
});

test('signs the same reviewed block hash as the bundled node, without changing fields', () => {
  const actual = signReviewedTransfer(key, block, block.previous, review);
  // The node randomizes the nonce; both signatures must verify against its hash.
  for (const signed of [signature, actual]) {
    assert.equal(verify(fromHex(signed), fromHex(hash), publicKey), true);
  }
  assert.equal(signReviewedTransfer(key, block, block.previous, {...review, amount: `00${review.amount}`}), actual);
  for (const prefix of ['nano_', 'xrb_']) {
    const legacyRecipient = block.link_as_account.replace('wyrd_', prefix);
    assert.throws(() => signReviewedTransfer(key, {...block, link_as_account: legacyRecipient}, block.previous,
      {...review, recipient: legacyRecipient}), /Invalid transfer account/);
  }
});

test('refuses wrong keys, mismatched review details and ambiguous or malformed blocks', () => {
  assert.throws(() => signReviewedTransfer(new Uint8Array(32), block, block.previous, review), /key does not match/);
  for (const change of [
    {account: review.recipient}, {link_as_account: accountId}, {balance: '1'},
    {balance: 1}, {balance: String(1n << 128n)}, {subtype: 'receive'}, {type: 'send'},
    {previous: '0'.repeat(64)}, {previous: 'AB'}, {representative: accountId.slice(0, -1) + '1'},
    {link: 'FF'.repeat(32)}, {signature}, {work: '0'.repeat(16)},
  ]) {
    assert.throws(() => signReviewedTransfer(key, {...block, ...change}, block.previous, review));
  }
  assert.throws(() => signReviewedTransfer(key, block, 'AB'.repeat(32), review));
  for (const change of [{amount: '0'}, {amount: '1'}, {balance: '1'}, {balance: undefined}]) {
    assert.throws(() => signReviewedTransfer(key, block, block.previous, {...review, ...change}));
  }
});

test('signs a representative change that preserves the balance and uses a zero link', () => {
  const representative = accountId;
  const changeBlock = {type: 'state', subtype: 'change', account: review.accountId, previous: block.previous,
    representative, balance: review.balance, link: '0'.repeat(64)};
  const changeReview = {accountId: review.accountId, frontier: block.previous, balance: review.balance,
    previousRepresentative: review.recipient, representative};
  validateRepresentativeChangeTemplate(changeBlock, block.previous, changeReview);
  const actual = signReviewedRepresentativeChange(key, changeBlock, block.previous, changeReview);
  const message = new Uint8Array(176);
  message[31] = 6;
  message.set(getPublicKey(key), 32);
  message.set(fromHex(block.previous), 64);
  message.set(getPublicKey(key), 96);
  let value = BigInt(review.balance);
  for (let index = 143; index >= 128; index--) {
    message[index] = Number(value & 255n);
    value >>= 8n;
  }
  const changeHash = blake2b(message, {dkLen: 32});
  assert.equal(verify(fromHex(actual), changeHash, getPublicKey(key)), true);
  assert.throws(() => validateRepresentativeChangeTemplate({...changeBlock, balance: '1'}, block.previous, changeReview));
  assert.throws(() => validateRepresentativeChangeTemplate({...changeBlock, representative: review.recipient}, block.previous,
    {...changeReview, previousRepresentative: review.recipient, representative: review.recipient}));
  assert.throws(() => validateRepresentativeChangeTemplate({...changeBlock, link: 'AB'.repeat(32)}, block.previous, changeReview));
});

test('rejects malformed key and challenge inputs', () => {
  assert.throws(() => deriveAccountId(new Uint8Array(31)), /32-byte signing key/);
  assert.throws(() => signEnrollmentChallenge(key, new Uint8Array(33)), /32-byte enrollment challenge/);
});
