import {apiRequest} from './api.mjs';

export const enrollmentPath = '/wallet/enrollment';

export function createEnrollmentPayload(passphrase, challenge, signal) {
  signal.throwIfAborted();
  const worker = new Worker(new URL('./enrollment-worker.mjs', import.meta.url), {type: 'module'});
  return new Promise((resolve, reject) => {
    const onAbort = () => finish(reject, signal.reason);
    function finish(callback, value) {
      signal.removeEventListener('abort', onAbort);
      worker.terminate();
      callback(value);
    }
    const failure = () => finish(reject, new Error('Could not prepare your wallet key.'));
    signal.addEventListener('abort', onAbort, {once: true});
    worker.onmessage = ({data}) => data ? finish(resolve, data) : failure();
    worker.onerror = failure;
    worker.onmessageerror = failure;
    try {
      worker.postMessage({passphrase, challenge});
    } catch {
      failure();
    }
  });
}

export function saveEnrollment(payload, signal) {
  return apiRequest(enrollmentPath, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(payload),
    signal,
  });
}
