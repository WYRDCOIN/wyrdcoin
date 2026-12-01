export function setupPassphraseVisibility(form) {
  const toggle = form.querySelector('[data-passphrase-toggle]');
  if (!toggle) return;
  const fields = toggle.getAttribute('aria-controls').trim().split(/\s+/)
    .map(id => form.ownerDocument.getElementById(id))
    .filter(field => form.contains(field));

  function setVisible(visible) {
    for (const field of fields) field.type = visible ? 'text' : 'password';
  }

  toggle.addEventListener('change', () => setVisible(toggle.checked));
  form.addEventListener('reset', () => setVisible(false));
  setVisible(toggle.checked);
}
