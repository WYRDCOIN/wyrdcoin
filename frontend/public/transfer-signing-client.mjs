import {TransferSigningError} from './wallet-signing.mjs';

export function signTransferLocally(request, signal) {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    let worker;
    try {
      worker = new Worker(new URL('./transfer-signing-worker.mjs', import.meta.url), {type: 'module'});
    } catch {
      throw new TransferSigningError('worker-unavailable', 'Could not start the signing worker.');
    }
    let finished = false;
    function finish(result, fallback = 'signing-failed') {
      if (finished) return;
      finished = true;
      signal.removeEventListener('abort', abort);
      worker.terminate();
      if (typeof result === 'string' && /^[0-9A-F]{128}$/.test(result)) resolve(result);
      else reject(new TransferSigningError(result?.error ?? fallback, 'Local signing failed.'));
    }
    const abort = () => finish();
    signal.addEventListener('abort', abort, {once: true});
    worker.onmessage = event => finish(event.data);
    worker.onerror = event => {
      event.preventDefault();
      finish(undefined, 'worker-unavailable');
    };
    worker.onmessageerror = () => finish();
    try {
      worker.postMessage(request);
    } catch {
      finish();
    }
  });
}
