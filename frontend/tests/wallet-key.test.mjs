import assert from 'node:assert/strict';
import test from 'node:test';
import {openWalletKey, sealWalletKey} from '../public/wallet-key.mjs';

// Synthetic fixture generated independently using Python argon2-cffi and cryptography.
const passphrase = 'fixture passphrase  ☃';
const account = 'test_account';
const signingKey = Uint8Array.from({length: 32}, (_, i) => i);
const fixture = {
  version: 1,
  salt: 'AAECAwQFBgcICQoLDA0ODw==',
  nonce: 'EBESExQVFhcYGRob',
  ciphertext: 'O1+mltOgt7048tXfjuJMYzHa3NCzDPigTfQJeTfPNicW3v56q6P/q5Rv7kO2re0P',
};

test('opens a version 1 envelope from an independent implementation', async () => {
  assert.deepEqual(await openWalletKey(fixture, passphrase, account), signingKey);
});

test('seals a key with a new salt and nonce and opens it', async () => {
  const first = await sealWalletKey(signingKey, passphrase, account);
  const second = await sealWalletKey(signingKey, passphrase, account);
  assert.notEqual(first.salt, second.salt);
  assert.notEqual(first.nonce, second.nonce);
  assert.notEqual(first.ciphertext, second.ciphertext);
  assert.deepEqual(await openWalletKey(first, passphrase, account), signingKey);
});

test('rejects wrong passphrases, changed accounts, and tampered ciphertext', async () => {
  await assert.rejects(openWalletKey(fixture, 'incorrect', account), /Could not unlock/);
  await assert.rejects(openWalletKey(fixture, passphrase, 'different_account'), /Could not unlock/);
  const modified = {...fixture, ciphertext: 'A' + fixture.ciphertext.slice(1)};
  await assert.rejects(openWalletKey(modified, passphrase, account), /Could not unlock/);
});

test('rejects unsupported versions and malformed envelopes', async () => {
  await assert.rejects(openWalletKey({...fixture, version: 2}, passphrase, account), /Unsupported/);
  await assert.rejects(openWalletKey({...fixture, salt: ''}, passphrase, account), /Invalid encrypted/);
  await assert.rejects(openWalletKey({...fixture, nonce: fixture.salt}, passphrase, account), /Invalid encrypted/);
});
