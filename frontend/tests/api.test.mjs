import assert from 'node:assert/strict';
import test from 'node:test';
import {apiRequest, APIError, sessionEvents} from '../public/api.mjs';

function respond(t, body, status, type) {
  return t.mock.method(globalThis, 'fetch', async () => new Response(body, {
    status,
    headers: type ? {'Content-Type': type} : {},
  }));
}

function isError(status, message) {
  return error => error instanceof APIError && error.status === status && error.message === message;
}

test('uses same-origin cookie requests and preserves raw amount strings', async t => {
  const fetch = respond(t, '{"balance":"9007199254740993"}', 200, 'application/json');
  assert.deepEqual(await apiRequest('/wallet'), {balance: '9007199254740993'});
  const [url, options] = fetch.mock.calls[0].arguments;
  assert.equal(url, '/api/wallet');
  assert.equal(options.credentials, 'same-origin');
  assert.equal(options.mode, 'same-origin');
  assert.equal(options.cache, 'no-store');
});

test('returns null for an empty successful response', async t => {
  respond(t, null, 204);
  assert.equal(await apiRequest('/auth/logout', {method: 'POST'}), null);
});

test('reports JSON and plain-text error messages', async t => {
  const fetch = respond(t, '{"message":"Invalid amount"}', 400, 'application/json; charset=utf-8');
  fetch.mock.mockImplementationOnce(async () => new Response('method not allowed\n', {
    status: 405,
    headers: {'Content-Type': 'text/plain; charset=utf-8'},
  }), 1);
  await assert.rejects(apiRequest('/wallet'), isError(400, 'Invalid amount'));
  await assert.rejects(apiRequest('/wallet'), isError(405, 'method not allowed'));
});

test('signals sign-out even if a 401 has no body', async t => {
  respond(t, null, 401);
  const listener = t.mock.fn();
  sessionEvents.addEventListener('signed-out', listener, {once: true});
  t.after(() => sessionEvents.removeEventListener('signed-out', listener));
  await assert.rejects(apiRequest('/auth/me'), isError(401, 'Request failed (401).'));
  assert.equal(listener.mock.callCount(), 1);
});

test('reports a proxy error without exposing its HTML', async t => {
  respond(t, '<html>Bad Gateway</html>', 502, 'text/html');
  await assert.rejects(apiRequest('/auth/me'), isError(502, 'Request failed (502).'));
});

test('distinguishes network failures from HTTP errors', async t => {
  t.mock.method(globalThis, 'fetch', async () => { throw new TypeError('Failed to fetch'); });
  await assert.rejects(apiRequest('/auth/me'), isError(undefined, 'Could not reach the wallet service.'));
});

test('reports malformed JSON on a successful response', async t => {
  respond(t, '{', 200, 'application/json');
  await assert.rejects(apiRequest('/auth/me'), isError(200, 'Could not read the wallet service response.'));
});
