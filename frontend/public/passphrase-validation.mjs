export function setupPassphraseValidation(form) {
  const passphrase = form.querySelector('#new-passphrase');
  const confirmation = form.querySelector('#confirm-passphrase');
  const lengthStatus = form.querySelector('#passphrase-length');
  const matchStatus = form.querySelector('#passphrase-match');
  const {minLength, maxLength} = passphrase;

  function show(status, message, valid) {
    // Don't re-announce the same message on every keystroke.
    if (status.textContent !== message) status.textContent = message;
    status.dataset.valid = String(valid);
  }

  function update(value, repeated) {
    const lengthOK = value.length >= minLength && value.length <= maxLength;
    const matches = repeated !== '' && repeated === value;
    const mismatch = repeated !== '' && !matches;
    const mismatchMessage = 'Passphrases do not match.';
    // HTML handles required and length constraints; add the cross-field rule
    // to the same native validation so it can block submission and focus the field.
    confirmation.setCustomValidity(mismatch ? mismatchMessage : '');
    show(lengthStatus, lengthOK ? 'Length requirement met.'
      : value.length > maxLength ? `Use no more than ${maxLength} characters.`
      : value ? `Too short — use at least ${minLength} characters.` : `Use at least ${minLength} characters.`, lengthOK);
    show(matchStatus, matches ? 'Passphrases match.'
      : mismatch ? mismatchMessage : 'Enter the same passphrase again.', matches);
    return lengthOK && matches;
  }

  function refresh() {
    return update(passphrase.value, confirmation.value);
  }

  for (const event of ['input', 'change']) form.addEventListener(event, refresh);
  form.addEventListener('reset', () => update(passphrase.defaultValue, confirmation.defaultValue));
  refresh();
  return refresh;
}
