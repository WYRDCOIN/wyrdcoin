import assert from 'node:assert/strict';
import test from 'node:test';
import {createPendingView, pendingExpiry} from '../public/pending.mjs';
import {copy} from '../public/copy.mjs';

function fixture() {
  const element = () => ({
    textContent: '', children: [], hidden: true,
    append(...nodes) { this.children.push(...nodes); },
    replaceChildren() { this.children = []; },
  });
  const section = element();
  const list = {...element(), ownerDocument: {createElement: element}};
  return {section, list, view: createPendingView({section, list})};
}

test('renders transfer and claim intents with exact amounts and expiry', () => {
  const {section, list, view} = fixture();
  assert.equal(section.hidden, true);
  view.setPending([
    {type: 'transfer', account: 'a', recipient: 'b', amount: '4000000000000000000000000000000',
      expiresAt: '2026-12-09T19:00:00.123456789Z'},
    {type: 'claim', account: 'a', source: 'c', amount: '1000000000000000000000000000000', expiresAt: '2026-12-09T19:00:00Z'},
  ]);
  assert.equal(section.hidden, false);
  assert.equal(list.children.length, 2);
  const [transfer, claim] = list.children;
  const pairs = nodes => nodes.filter((_, index) => index % 2 === 0)
    .map((term, index) => [term.textContent, nodes[index * 2 + 1].textContent]);
  const transferFields = pairs(transfer.children[0].children);
  assert.deepEqual(transferFields, [
    [copy.pendingType, copy.pendingTransfer],
    [copy.pendingRecipient, 'b'],
    [copy.amount, '4'],
    [copy.pendingExpires, '2026-12-09 19:00:00' + copy.utc],
  ]);
  const claimFields = pairs(claim.children[0].children);
  assert.deepEqual(claimFields, [
    [copy.pendingType, copy.pendingClaim],
    [copy.pendingSource, 'c'],
    [copy.amount, '1'],
    [copy.pendingExpires, '2026-12-09 19:00:00' + copy.utc],
  ]);
});

test('hides the section when the list is empty and resets', () => {
  const {section, list, view} = fixture();
  view.setPending([{type: 'transfer', account: 'a', recipient: 'b', amount: '40',
    expiresAt: '2026-12-09T19:00:00Z'}]);
  assert.equal(section.hidden, false);
  view.setPending([]);
  assert.equal(section.hidden, true);
  assert.equal(list.children.length, 0);
  view.setPending([{type: 'claim', account: 'a', source: 'c', amount: '40',
    expiresAt: '2026-12-09T19:00:00Z'}]);
  view.reset();
  assert.equal(section.hidden, true);
  assert.equal(list.children.length, 0);
});

test('formats expiries and tolerates unusable timestamps', () => {
  assert.equal(pendingExpiry('2026-12-09T19:00:00.5Z'), `2026-12-09 19:00:00${copy.utc}`);
  assert.equal(pendingExpiry('not a timestamp'), null);
  assert.equal(pendingExpiry(12345), null);
});