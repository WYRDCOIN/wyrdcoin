import assert from 'node:assert/strict';
import test from 'node:test';
import {createClaimView} from '../public/claim.mjs';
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

test('a first claim must start from zero with the recipient as representative', () => {
  const fixture = claimFixtures[0];
  const {block, root} = fixture;
  const review = reviewOf(fixture);
  assert.throws(() => validateClaimTemplate({...block, balance: '41'}, root, {...review, balance: '1'}));
  const representative = transferReview.recipient;
  assert.throws(() => validateClaimTemplate({...block, representative}, root, {...review, representative}));
});

for (const outcome of ['accepted', 'stale', 'uncertain', 'refresh failed', 'cancel', 'sign-out', 'expiry']) {
  test(`claim flow: ${outcome}`, async t => {
    const fixture = claimFixtures[0];
    const {block, amount, balance, root, signature, work} = fixture;
    const elements = new Map();
    const section = {querySelector(id) {
      if (!elements.has(id)) elements.set(id, Object.assign(new EventTarget(), {value: '', focus() {}}));
      return elements.get(id);
    }};
    const get = id => section.querySelector(`#claim-${id}`);
    const requests = [];
    const workers = [];
    const refreshes = [];
    let locked = false, finishRefresh;
    const refreshing = new Promise(resolve => { finishRefresh = resolve; });
    const publishes = ['accepted', 'stale', 'uncertain', 'refresh failed'].includes(outcome);
    const override = (name, value) => {
      const descriptor = Object.getOwnPropertyDescriptor(globalThis, name);
      Object.defineProperty(globalThis, name, {configurable: true, value});
      t.after(() => descriptor ? Object.defineProperty(globalThis, name, descriptor) : delete globalThis[name]);
    };
    t.mock.timers.enable({apis: ['setTimeout', 'Date']});
    override('isSecureContext', true);
    override('Worker', class {
      constructor(url) { this.url = url.pathname; workers.push(this); }
      postMessage(request) {
        if (this.url.endsWith('/transfer-signing-worker.mjs')) {
          assert.equal(request.operation, 'claim');
          assert.equal(request.passphrase, 'local-only');
          queueMicrotask(() => this.onmessage({data: signature}));
        } else {
          assert.deepEqual(request, {workRoot: root, workThreshold: 'ffc0000000000000'});
        }
      }
      terminate() { this.terminated = true; }
    });
    override('fetch', async (url, options) => {
      requests.push([url, options.body]);
      if (url.endsWith('/claim')) {
        assert.equal(locked, true);
        if (outcome === 'uncertain') return Response.json({message: 'internal error'}, {status: 500});
        if (outcome === 'stale') return Response.json({message: 'stale'}, {status: 409});
        return Response.json({hash: fixture.hash});
      }
      const data = url.endsWith('/claim/prepare')
        ? {claim_id: 'opaque', expires_at: new Date(Date.now() + 10_000).toISOString(), amount,
          previous: block.previous, representative: block.representative,
          work_root: root, work_threshold: 'ffc0000000000000', block}
        : {account_id: block.account, encrypted_key: {version: 1}};
      return Response.json(data);
    });
    const view = createClaimView(section, {
      beginOperation() {
        assert.equal(locked, false);
        locked = true;
        return () => { locked = false; };
      },
      async refreshWallet(account, signal, checkHistory) {
        assert.equal(locked, true);
        assert.equal(signal.aborted, false);
        refreshes.push([account, checkHistory]);
        await refreshing;
        if (outcome === 'refresh failed') throw new Error('unavailable');
        return '40';
      },
    });
    view.setAccount(block.account, balance);
    await view.prepare({reference: block.link, amount});
    assert.equal(get('review').hidden, false);
    assert.equal(locked, true);
    get('passphrase').value = 'local-only';
    get('unlock').dispatchEvent(new Event('submit', {cancelable: true}));
    get('unlock').dispatchEvent(new Event('submit', {cancelable: true}));
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(workers.length, 2);
    assert.equal(workers[0].terminated, true);
    if (outcome === 'cancel') get('cancel').dispatchEvent(new Event('click'));
    if (outcome === 'sign-out') view.reset();
    if (outcome === 'expiry') t.mock.timers.tick(10_001);
    workers[1].onmessage({data: work});
    await new Promise(resolve => setImmediate(resolve));
    if (publishes || outcome === 'expiry') {
      assert.equal(locked, true);
      assert.equal(get('cancel').hidden, true);
      await view.prepare({reference: block.link, amount});
    }
    finishRefresh();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(locked, outcome === 'refresh failed');
    assert.equal(workers[1].terminated, true);
    assert.equal(get('review').hidden, true);
    assert.equal(get('passphrase').value, '');
    const expected = [[`/api/wallet/${block.account}/claim/prepare`, JSON.stringify({reference: block.link})],
      ['/api/wallet/enrollment', undefined]];
    if (publishes) expected.push([`/api/wallet/${block.account}/claim`, JSON.stringify({claim_id: 'opaque', signature, work})]);
    assert.deepEqual(requests, expected);
    assert.deepEqual(refreshes, publishes || outcome === 'expiry' ? [[block.account, outcome === 'uncertain']] : []);
    assert.match(get('status').textContent, {accepted: /accepted.*Check transaction history/, stale: /expired or wallet changed/,
      uncertain: /unknown.*Check the refreshed balance/, 'refresh failed': /accepted.*Reload/, cancel: /canceled/, 'sign-out': /^$/, expiry: /expired/}[outcome]);
  });
}
