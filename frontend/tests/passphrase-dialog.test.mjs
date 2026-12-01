import assert from 'node:assert/strict';
import test from 'node:test';
import {createPassphraseDialog} from '../public/passphrase-dialog.mjs';

function fixture() {
  const nodes = new Map();
  const get = id => {
    if (!nodes.has(id)) nodes.set(id, Object.assign(new EventTarget(), {
      id, value: '', defaultValue: '', type: 'password', dataset: {},
      minLength: 16, maxLength: 256,
      setAttribute() {}, removeAttribute() {}, setCustomValidity(message) { this.validationMessage = message; },
    }));
    return nodes.get(id);
  };
  const form = get('passphrase-form');
  const input = get('new-passphrase');
  const confirmation = get('confirm-passphrase');
  const visibility = get('visibility');
  visibility.getAttribute = () => 'new-passphrase confirm-passphrase';
  form.ownerDocument = {getElementById: get};
  form.querySelector = selector => selector.startsWith('#') ? get(selector.slice(1)) : visibility;
  form.contains = field => field === input || field === confirmation;
  form.reset = () => {
    form.dispatchEvent(new Event('reset'));
    input.value = confirmation.value = '';
    visibility.checked = false;
  };
  const dialog = Object.assign(get('dialog'), {
    open: false, querySelector: form.querySelector,
    showModal() { this.open = true; },
    close() { this.open = false; this.dispatchEvent(new Event('close')); },
  });
  return {get, dialog, request: createPassphraseDialog(dialog), input, confirmation, visibility,
    submit: () => form.dispatchEvent(new Event('submit', {cancelable: true}))};
}

const unlock = {title: 'Unlock wallet', action: 'Claim'};

test('one modal handles setup confirmation and later unlock without retaining input', async () => {
  const {get, dialog, request, input, confirmation, visibility, submit} = fixture();
  const {signal} = new AbortController();
  const setup = request({title: 'Set up your wallet', action: 'Create wallet', setup: true}, signal);
  assert.equal(dialog.open, true);
  assert.equal(confirmation.disabled, false);
  input.value = 'a synthetic passphrase';
  confirmation.value = 'does not match';
  submit();
  assert.equal(dialog.open, true);
  assert.match(confirmation.validationMessage, /do not match/);
  confirmation.value = input.value;
  visibility.checked = true;
  visibility.dispatchEvent(new Event('change'));
  assert.equal(input.type, 'text');
  submit();
  assert.equal(await setup, 'a synthetic passphrase');
  assert.equal(dialog.open, false);
  assert.equal(input.value, '');
  assert.equal(confirmation.value, '');
  assert.equal(input.type, 'password');

  const signing = request(unlock, signal);
  assert.equal(get('passphrase-title').textContent, unlock.title);
  assert.equal(confirmation.disabled, true);
  assert.equal(input.minLength, 0);
  input.value = 'local only';
  submit();
  assert.equal(await signing, 'local only');
  assert.equal(input.value, '');
});

test('confirmation mode submits without a passphrase and restores the fields on the next unlock', async () => {
  const {get, input, request, submit} = fixture();
  const {signal} = new AbortController();
  const review = request({title: 'Send', action: 'Send', confirmationOnly: true}, signal);
  assert.equal(input.disabled, true);
  assert.equal(get('passphrase-entry-fields').hidden, true);
  assert.equal(get('passphrase-visibility').hidden, true);
  submit();
  assert.equal(await review, true);

  const signing = request(unlock, signal);
  assert.equal(input.disabled, false);
  assert.equal(get('passphrase-entry-fields').hidden, false);
  input.value = 'local only';
  submit();
  assert.equal(await signing, 'local only');
});

for (const action of ['Escape', 'Cancel', 'abort']) {
  test(`${action} closes the dialog and releases no passphrase`, async () => {
    const {get, input, dialog, request} = fixture();
    const controller = new AbortController();
    const pending = request(unlock, controller.signal);
    input.value = 'do not retain';
    if (action === 'Escape') dialog.dispatchEvent(new Event('cancel', {cancelable: true}));
    if (action === 'Cancel') get('passphrase-cancel').dispatchEvent(new Event('click'));
    if (action === 'abort') controller.abort();
    assert.equal(await pending, null);
    assert.equal(dialog.open, false);
    assert.equal(input.value, '');
  });
}
