import {apiRequest} from './api.mjs';

const path = '/wallet/preferences';

export function createWalletPreferences({checkbox, status, setAutoClaim}) {
  let account, request;

  function reset() {
    account = undefined;
    request?.abort();
    request = undefined;
    checkbox.checked = false;
    checkbox.disabled = true;
    status.textContent = '';
    setAutoClaim(false);
  }

  async function load(accountId) {
    reset();
    account = accountId;
    const controller = request = new AbortController();
    const {signal} = controller;
    try {
      const preferences = await apiRequest(path, {signal});
      signal.throwIfAborted();
      if (typeof preferences?.auto_claim !== 'boolean') throw new Error('Invalid wallet preference.');
      checkbox.checked = preferences.auto_claim;
      setAutoClaim(preferences.auto_claim);
      checkbox.disabled = false;
    } catch {
      if (!signal.aborted) status.textContent = 'Couldn’t load the automatic claiming preference. Reload to try again.';
    } finally {
      if (request === controller) request = undefined;
    }
  }

  checkbox.addEventListener('change', async () => {
    if (checkbox.disabled || !account || request) return;
    const autoClaim = checkbox.checked;
    const controller = request = new AbortController();
    const {signal} = controller;
    setAutoClaim(false); // Fail closed until the server confirms the preference.
    checkbox.disabled = true;
    status.textContent = '';
    try {
      await apiRequest(path, {method: 'PUT', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({auto_claim: autoClaim}), signal});
      signal.throwIfAborted();
      setAutoClaim(autoClaim);
      checkbox.disabled = false;
    } catch {
      if (!signal.aborted) {
        checkbox.checked = false;
        status.textContent = 'Couldn’t verify the saved preference. Automatic claiming is off for this page; reload to check.';
      }
    } finally {
      if (request === controller) request = undefined;
    }
  });
  reset();
  return {load, reset};
}
