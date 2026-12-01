import assert from 'node:assert/strict';
import test from 'node:test';
import {getPublicKey, verify} from '../public/vendor/wallet-curve.mjs';
import {deriveAccountId, generateSigningKey, signEnrollmentChallenge} from '../public/wallet-signing.mjs';

const fromHex = hex => new Uint8Array(Buffer.from(hex, 'hex'));
const key = Uint8Array.from({length: 32}, (_, i) => i);
// Public values from the bundled dev node's --key_expand for the synthetic key.
const publicKey = fromHex('F65333FA6303B6A23DEFD7DE2AF8AA461CB047CCBF12D4EDD29EF3B1EBA6706B');
const accountId = 'nano_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs';

test('derives the same public key and account ID as the bundled node', () => {
  assert.deepEqual(getPublicKey(key), publicKey);
  assert.equal(deriveAccountId(key), accountId);
});

test('verifies the bundled dev genesis block signature', () => {
  const genesisHash = fromHex('04270D7F11C4B2B472F2854C5A59F2A7E84226CE9ED799DE75744BD7D85FC9D9');
  const genesisPublicKey = fromHex('B0311EA55708D6A53C75CDBF88300259C6D018522FE3D4D0A242E431F9E8B6D0');
  const genesisSignature = fromHex('ECDA914373A2F0CA1296475BAEE40500A7F0A7AD72A5A80C81D7FAB7F6C802B2CC7DB50F5DD0FB25B2EF11761FA7344A158DD5A700B21BD47DE5BD0F63153A02');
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

test('rejects malformed key and challenge inputs', () => {
  assert.throws(() => deriveAccountId(new Uint8Array(31)), /32-byte signing key/);
  assert.throws(() => signEnrollmentChallenge(key, new Uint8Array(33)), /32-byte enrollment challenge/);
});
