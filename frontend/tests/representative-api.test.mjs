import test from 'node:test';
import assert from 'node:assert/strict';
import {fetchRepresentativeStatus, prepareRepresentativeChange, publishRepresentativeChange, representativeChangeOutcomeUnknown} from '../public/representative-api.mjs';
import {review, block} from './transfer-fixture.mjs';

const account = review.accountId;
const target = account;
const current = review.recipient;
const stateBlock = {type: 'state', subtype: 'change', account, previous: block.previous, representative: target,
  balance: review.balance, link: '0'.repeat(64)};
const status = {open: true, is_default: false, current_representative: current, default_representative: target};

function response(t, callback) {
  t.mock.method(globalThis, 'fetch', async (url, options) => callback(String(url), options));
}

test('fetches authenticated representative status and validates its fields', async t => {
  response(t, async url => {
    assert.equal(url, `/api/wallet/${encodeURIComponent(account)}/representative/status`);
    return Response.json(status);
  });
  assert.deepEqual(await fetchRepresentativeStatus(account, new AbortController().signal), status);
});

test('prepares a change only for the currently reported representative and target', async t => {
  const intent = {change_id: 'opaque-change', expires_at: new Date(Date.now() + 60_000).toISOString(),
    previous_representative: current, representative: target, work_root: block.previous,
    work_threshold: 'ffc0000000000000', block: stateBlock};
  response(t, async (url, options) => {
    assert.equal(url, `/api/wallet/${encodeURIComponent(account)}/representative/prepare`);
    assert.equal(options.method, 'POST');
    assert.deepEqual(JSON.parse(options.body), {representative: target});
    return Response.json(intent);
  });
  const result = await prepareRepresentativeChange(account, status, new AbortController().signal);
  assert.equal(result.prepared.change_id, 'opaque-change');
  assert.deepEqual(result.review, {accountId: account, frontier: block.previous, balance: review.balance,
    previousRepresentative: current, representative: target});
});

test('rejects mismatched representative templates before signing', async t => {
  response(t, async () => Response.json({change_id: 'opaque-change', expires_at: new Date(Date.now() + 60_000).toISOString(),
    previous_representative: account, representative: target, work_root: block.previous,
    work_threshold: 'ffc0000000000000', block: stateBlock}));
  await assert.rejects(prepareRepresentativeChange(account, status, new AbortController().signal), /Unexpected representative change intent/);
});

test('publishes only the signed intent fields and classifies unknown outcomes', async t => {
  response(t, async (url, options) => {
    assert.equal(url, `/api/wallet/${encodeURIComponent(account)}/representative`);
    assert.equal(options.method, 'POST');
    assert.deepEqual(JSON.parse(options.body), {change_id: 'opaque-change', signature: 'A'.repeat(128), work: '0'.repeat(16)});
    return Response.json({hash: 'A'.repeat(64)});
  });
  assert.equal(await publishRepresentativeChange(account, 'opaque-change', 'A'.repeat(128), '0'.repeat(16), new AbortController().signal), 'A'.repeat(64));
  assert.equal(representativeChangeOutcomeUnknown(new Error('network failure')), true);
  assert.equal(representativeChangeOutcomeUnknown({status: 409}), false);
});
