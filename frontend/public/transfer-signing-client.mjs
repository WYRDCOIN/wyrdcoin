import {TransferSigningError} from './wallet-signing.mjs';
import {validUnlockDeadline} from './wallet-unlock.mjs';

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

// This channel permits only one outstanding request and never returns key data.
export function createWalletSigner(signal) {
  signal.throwIfAborted();
  const worker = new Worker(new URL('./transfer-signing-worker.mjs', import.meta.url), {type: 'module'});
  let pending, closed;
  function close(code = 'session-locked') {
    if (closed) return;
    closed = true;
    worker.terminate();
    signal.removeEventListener('abort', abort);
    pending?.reject(new TransferSigningError(code, 'Local signing session closed.'));
    pending = undefined;
  }
  const abort = () => close();
  signal.addEventListener('abort', abort, {once: true});
  worker.onerror = event => { event.preventDefault(); close('worker-unavailable'); };
  worker.onmessageerror = () => close('signing-failed');
  worker.onmessage = ({data}) => {
    if (!pending) return close('signing-failed');
    const {resolve, isValid} = pending;
    if (!isValid(data)) return close(data?.error ?? 'signing-failed');
    pending = undefined;
    resolve(data);
  };
  function request(data, isValid) {
    return new Promise((resolve, reject) => {
      if (closed || pending) return reject(new TransferSigningError('session-locked'));
      pending = {resolve, reject, isValid};
      try { worker.postMessage(data); } catch { close('signing-failed'); }
    });
  }
  const isSignature = value => typeof value === 'string' && /^[0-9A-F]{128}$/.test(value);
  const isUnlock = value => value?.unlocked === true && validUnlockDeadline(value.deadline);
  return {
    unlock: (accountId, encryptedKey, passphrase, persist) =>
      request({operation: 'unlock-session', accountId, encryptedKey, passphrase, persist}, isUnlock),
    restore: (accountId, record) => request({operation: 'restore-session', accountId, record}, isUnlock),
    signClaim: (block, workRoot, review) => request({operation: 'session-claim', block, workRoot, review}, isSignature),
    signTransfer: (block, workRoot, review) => request({operation: 'session-transfer', block, workRoot, review}, isSignature),
    signRepresentativeChange: (block, workRoot, review) => request({operation: 'session-representative-change', block, workRoot, review}, isSignature),
  };
}
