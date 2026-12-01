import {setupPassphraseValidation} from './passphrase-validation.mjs';
import {setupPassphraseVisibility} from './passphrase-visibility.mjs';

// The passphrase is never put in a form submission or in dialog.returnValue.
export function createPassphraseDialog(dialog) {
  const get = id => dialog.querySelector(`#${id}`);
  const form = get('passphrase-form');
  const input = get('new-passphrase');
  const confirmation = get('confirm-passphrase');
  const setupFields = get('passphrase-setup-fields');
  const lengthStatus = get('passphrase-length');
  const validate = setupPassphraseValidation(form);
  setupPassphraseVisibility(form);
  let pending;

  function finish(value = null) {
    if (!pending) return;
    const {resolve, signal, abort} = pending;
    pending = undefined;
    signal.removeEventListener('abort', abort);
    form.reset();
    if (dialog.open) dialog.close();
    resolve(value);
  }

  form.addEventListener('submit', event => {
    event.preventDefault();
    if (!pending) return;
    if (pending.confirmationOnly) finish(true);
    else if (input.value && (!pending.setup || validate())) finish(input.value);
  });
  get('passphrase-cancel').addEventListener('click', () => finish());
  dialog.addEventListener('cancel', event => { event.preventDefault(); finish(); });
  dialog.addEventListener('close', () => { if (!dialog.open) finish(); });

  return function requestPassphrase({title, description = '', action, setup = false, confirmationOnly = false}, signal) {
    if (signal.aborted || pending) return Promise.resolve(null);
    get('passphrase-title').textContent = title;
    const detail = get('passphrase-description');
    detail.textContent = description;
    detail.hidden = !description;
    get('passphrase-action').textContent = action;
    get('passphrase-entry-fields').hidden = get('passphrase-visibility').hidden = input.disabled = confirmationOnly;
    setupFields.hidden = confirmation.disabled = lengthStatus.hidden = !setup;
    input.autocomplete = setup ? 'new-password' : 'current-password';
    input.minLength = setup ? 16 : 0;
    if (setup) input.setAttribute('aria-describedby', lengthStatus.id);
    else input.removeAttribute('aria-describedby');
    return new Promise(resolve => {
      const abort = () => finish();
      pending = {resolve, signal, abort, setup, confirmationOnly};
      signal.addEventListener('abort', abort, {once: true});
      try { dialog.showModal(); } catch { finish(); }
    });
  };
}
