import test from 'node:test';
import assert from 'node:assert/strict';
import {createRepresentativeView} from '../public/representative.mjs';

function element() {
  const listeners = new Map();
  return {
    hidden: true,
    disabled: false,
    textContent: '',
    addEventListener(type, callback) { listeners.set(type, callback); },
    click() { return listeners.get('click')?.(); },
    focus() {},
  };
}

function viewFixture(api, withWallet) {
  const section = element(), button = element(), current = element(), status = element();
  const view = createRepresentativeView({section, button, current, status, claimQueue: withWallet, api});
  return {section, button, current, status, view};
}

const account = 'wyrd_account';
const defaultStatus = {open: true, is_default: false, current_representative: 'wyrd_current', default_representative: 'wyrd_default'};

test('shows the delegate action only for an open account that differs from the configured default', async t => {
  for (const result of [
    {...defaultStatus, is_default: true, current_representative: 'wyrd_default'},
    {...defaultStatus, open: false, current_representative: undefined},
    {...defaultStatus, default_representative: undefined},
  ]) {
    const fixture = viewFixture({fetchStatus: async () => result}, {async withWallet() {}});
    fixture.view.setAccount(account);
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(fixture.section.hidden, true);
    assert.equal(fixture.button.hidden, true);
  }
  const fixture = viewFixture({fetchStatus: async () => defaultStatus}, {async withWallet() {}});
  fixture.view.setAccount(account);
  await new Promise(resolve => setTimeout(resolve, 0));
  assert.equal(fixture.section.hidden, false);
  assert.equal(fixture.button.hidden, false);
  assert.match(fixture.current.textContent, /wyrd_current.*wyrd_default/);
});

test('one button click prepares, signs locally, and submits the change', async t => {
  const events = [];
  const api = {
    async fetchStatus() { return defaultStatus; },
    async prepare(gotAccount, gotStatus, signal) {
      assert.equal(gotAccount, account);
      assert.equal(gotStatus, defaultStatus);
      signal.throwIfAborted();
      events.push('prepare');
      return {prepared: {change_id: 'intent', block: {}, work_root: 'root', work_threshold: 'difficulty'},
        review: {}, deadline: Date.now() + 60_000};
    },
    async generateWork(root, threshold, signal) {
      assert.equal(root, 'root');
      assert.equal(threshold, 'difficulty');
      signal.throwIfAborted();
      events.push('work');
      return 'work';
    },
    async publish(gotAccount, intent, signature, work) {
      assert.equal(gotAccount, account);
      assert.equal(intent, 'intent');
      assert.equal(signature, 'signature');
      assert.equal(work, 'work');
      events.push('publish');
      return 'A'.repeat(64);
    },
  };
  const queue = {
    async withWallet(trigger, action, options) {
      assert.equal(trigger, fixture.button);
      assert.equal(options.actionLabel, 'Delegate to recommended representative');
      events.push('wallet');
      return action({accountId: account, signer: {async signRepresentativeChange() { events.push('sign'); return 'signature'; }},
        signal: new AbortController().signal});
    },
  };
  const fixture = viewFixture(api, queue);
  fixture.view.setAccount(account);
  await new Promise(resolve => setTimeout(resolve, 0));
  await fixture.button.click();
  assert.deepEqual(events, ['wallet', 'prepare', 'work', 'sign', 'publish']);
  assert.equal(fixture.button.hidden, true);
  assert.match(fixture.status.textContent, /Representative change submitted/);
});

test('hides the button when submit status is unknown to prevent blind resubmission', async t => {
  const fixture = viewFixture({
    async fetchStatus() { return defaultStatus; },
    async prepare() { return {prepared: {change_id: 'intent', block: {}, work_root: 'root', work_threshold: 'difficulty'}, review: {}, deadline: Date.now() + 60_000}; },
    async generateWork() { return 'work'; },
    async publish() { throw new Error('connection lost'); },
  }, {async withWallet(_trigger, action) {
    return action({accountId: account, signer: {async signRepresentativeChange() { return 'signature'; }}, signal: new AbortController().signal});
  }});
  fixture.view.setAccount(account);
  await new Promise(resolve => setTimeout(resolve, 0));
  await fixture.button.click();
  assert.equal(fixture.button.hidden, true);
  assert.match(fixture.status.textContent, /status is unknown/i);
});
