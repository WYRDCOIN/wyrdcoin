import assert from 'node:assert/strict';
import test from 'node:test';
import {createWalletPreferences} from '../public/wallet-preferences.mjs';

const turn = () => new Promise(resolve => setImmediate(resolve));

for (const succeeds of [true, false]) {
  test(`auto-claim only follows an acknowledged preference (save ${succeeds ? 'succeeds' : 'fails'})`, async t => {
    let complete;
    const writeResponse = new Promise(resolve => { complete = resolve; });
    const fetch = t.mock.method(globalThis, 'fetch', async (url, request) => {
      assert.equal(url, '/api/wallet/preferences');
      if (request.method === 'PUT') {
        assert.deepEqual(JSON.parse(request.body), {auto_claim: true});
        return writeResponse;
      }
      return Response.json({auto_claim: false});
    });
    const checkbox = new EventTarget();
    const status = {};
    let enabled;
    const preferences = createWalletPreferences({checkbox, status, setAutoClaim: value => { enabled = value; }});
    await preferences.load('account');
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event('change'));
    assert.equal(fetch.mock.callCount(), 2);
    assert.equal(enabled, false);
    assert.equal(checkbox.disabled, true);
    assert.equal(status.textContent, '');
    complete(new Response(null, {status: succeeds ? 204 : 500}));
    await turn();
    assert.equal(enabled, succeeds);
    assert.equal(checkbox.checked, succeeds);
    if (succeeds) assert.equal(status.textContent, '');
    else assert.match(status.textContent, /Couldn’t verify/);
    preferences.reset();
    assert.equal(enabled, false);
  });
}
