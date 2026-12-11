import assert from 'node:assert/strict';
import test from 'node:test';
import {workDifficulty} from '../public/transfer-work.mjs';
import {getPublicKey, verify} from '../public/vendor/wallet-curve.mjs';
import {signReviewedClaim, validateClaimTemplate} from '../public/wallet-signing.mjs';
import {claimFixtures} from './claim-fixture.mjs';
import {key, review as transferReview} from './transfer-fixture.mjs';

const fromHex = hex => new Uint8Array(Buffer.from(hex, 'hex'));
const reviewOf = ({block, amount, balance}) => ({accountId: block.account, reference: block.link,
  previous: block.previous, representative: block.representative, amount, balance});

for (const [index, fixture] of claimFixtures.entries()) {
  const {block, root, hash, signature, work} = fixture;
  const review = reviewOf(fixture);
  test(`claim ${index + 1} matches development-node signing and work fixtures`, () => {
    const actual = signReviewedClaim(key, Object.freeze(block), root, review);
    for (const signed of [actual, signature]) {
      assert.ok(verify(fromHex(signed), fromHex(hash), getPublicKey(key)));
    }
    assert.ok(workDifficulty(root, work) >= 0xffc0000000000000n);
  });
  test(`claim ${index + 1} rejects changed review data and malformed blocks`, () => {
    assert.throws(() => signReviewedClaim(new Uint8Array(32), block, root, review), {code: 'key-mismatch'});
    for (const change of [{link: 'EE'.repeat(32)}, {balance: '2'}, {previous: '12'},
      {account: transferReview.recipient}, {representative: transferReview.recipient}, {work}, {subtype: 'send'}]) {
      assert.throws(() => validateClaimTemplate({...block, ...change}, root, review));
    }
    assert.throws(() => validateClaimTemplate(block, root, {...review, amount: '39'}), {code: 'amount-mismatch'});
    assert.throws(() => validateClaimTemplate(block, 'FF'.repeat(32), review), {code: 'invalid-template'});
  });
}

test('a first claim can use a configured representative but must open from zero', () => {
  const fixture = claimFixtures[0];
  const {block, root} = fixture;
  const review = reviewOf(fixture);
  assert.throws(() => validateClaimTemplate({...block, balance: '41'}, root, {...review, balance: '1'}));

  const representative = transferReview.recipient;
  assert.doesNotThrow(() => validateClaimTemplate({...block, representative}, root, {...review, representative}));
  assert.throws(() => validateClaimTemplate({...block, representative: 'not-an-account'}, root,
    {...review, representative: 'not-an-account'}), {code: 'invalid-template'});
});
