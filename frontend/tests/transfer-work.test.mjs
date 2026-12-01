import assert from 'node:assert/strict';
import test from 'node:test';
import {generateTransferWork, workDifficulty} from '../public/transfer-work.mjs';
import {block} from './transfer-fixture.mjs';

const root = block.previous;
const threshold = 'ffc0000000000000';
// Independently computed with Python hashlib.blake2b(digest_size=8).
const nonce = '000000000000041e';
const difficulty = 0xffc4d15e6be4d3e7n;

test('generates a fixed-width nonce with the expected little-endian difficulty', () => {
  assert.equal(workDifficulty(root, nonce), difficulty);
  assert.equal(workDifficulty(root, '0000000000000000'), 0x5b554d0a0266df05n);
  assert.equal(generateTransferWork(root, threshold), nonce);
  assert.equal(generateTransferWork(root, difficulty.toString(16)), nonce);
  assert.notEqual(generateTransferWork(root, (difficulty + 1n).toString(16)), nonce);
});

test('worker accepts only public work parameters and returns the fixture nonce', async t => {
  const replies = [];
  globalThis.self = {postMessage: value => replies.push(value)};
  t.after(() => { delete globalThis.self; });
  await import('../public/transfer-work-worker.mjs');
  self.onmessage({data: {workRoot: root, workThreshold: threshold}});
  self.onmessage({data: {workRoot: root}});
  assert.deepEqual(replies, [nonce, null]);
});

test('rejects malformed roots and thresholds before searching', () => {
  assert.throws(() => generateTransferWork('xyz', threshold), /work root/);
  for (const value of [undefined, 1, '', '0000000000000000', `0x${threshold}`, 'g'.repeat(16)]) {
    assert.throws(() => generateTransferWork(root, value), /work threshold/);
  }
});
