import assert from 'node:assert/strict';
import test from 'node:test';
import {setupPassphraseValidation} from '../public/passphrase-validation.mjs';

test('updates length and match independently and clears feedback on reset', () => {
  const entry = {value: '', defaultValue: '', minLength: 16, maxLength: 256};
  const confirmation = {
    value: '', defaultValue: '', validationMessage: '',
    setCustomValidity(message) { this.validationMessage = message; },
  };
  const length = {textContent: '', dataset: {}};
  const match = {textContent: '', dataset: {}};
  const form = new EventTarget();
  form.querySelector = selector => ({
    '#new-passphrase': entry, '#confirm-passphrase': confirmation,
    '#passphrase-length': length, '#passphrase-match': match,
  })[selector];
  const validate = setupPassphraseValidation(form);
  assert.match(length.textContent, /at least 16 characters/);
  assert.equal(match.textContent, 'Enter the same passphrase again.');

  entry.value = confirmation.value = 'short';
  form.dispatchEvent(new Event('input'));
  assert.match(length.textContent, /Too short/);
  assert.equal(match.textContent, 'Passphrases match.');
  assert.equal(validate(), false);

  entry.value = 'x'.repeat(16);
  form.dispatchEvent(new Event('input'));
  assert.equal(length.textContent, 'Length requirement met.');
  assert.equal(match.textContent, 'Passphrases do not match.');
  assert.equal(confirmation.validationMessage, match.textContent);
  assert.equal(validate(), false);

  confirmation.value = entry.value;
  form.dispatchEvent(new Event('input'));
  assert.equal(validate(), true);
  assert.equal(match.dataset.valid, 'true');
  assert.equal(confirmation.validationMessage, '');

  entry.value = confirmation.value = 'x'.repeat(257);
  assert.equal(validate(), false);
  assert.match(length.textContent, /no more than 256/);

  confirmation.value = 'different';
  form.dispatchEvent(new Event('input'));
  assert.notEqual(confirmation.validationMessage, '');
  form.dispatchEvent(new Event('reset'));
  assert.equal(confirmation.validationMessage, '');
  assert.equal(length.textContent, 'Use at least 16 characters.');
  assert.equal(match.textContent, 'Enter the same passphrase again.');
});
