import {openWalletKey, WalletKeyError} from './wallet-key.mjs';
import {openWalletUnlock, sealWalletUnlock, validUnlockDeadline, walletUnlockMs} from './wallet-unlock.mjs';
import {deriveAccountId, signReviewedClaim, signReviewedRepresentativeChange, signReviewedTransfer, TransferSigningError, validateClaimTemplate, validateRepresentativeChangeTemplate, validateTransferTemplate} from './wallet-signing.mjs';

// Session keys belong to this worker only. The page can terminate the worker
// earlier; the worker independently enforces the absolute session lifetime.
let session, opening;
function closeSession() {
  session?.key.fill(0);
  clearTimeout(session?.timer);
  session = undefined;
  self.close();
}

function errorReply(error) {
  return {error: error instanceof WalletKeyError || error instanceof TransferSigningError ? error.code : 'signing-failed'};
}

async function openSession(request) {
  let key;
  opening = true;
  try {
    const {accountId, encryptedKey, record, persist} = request;
    const restoring = request.operation === 'restore-session';
    const unlocking = restoring ? openWalletUnlock(record, accountId) :
      openWalletKey(encryptedKey, request.passphrase, accountId);
    request.passphrase = '';
    key = await unlocking;
    if (deriveAccountId(key) !== accountId) throw new TransferSigningError('key-mismatch');
    const deadline = restoring ? record.deadline : Date.now() + walletUnlockMs;
    let saved;
    if (!restoring && persist) {
      try { saved = await sealWalletUnlock(key, accountId, deadline); } catch { /* Still unlock in memory. */ }
    }
    if (!validUnlockDeadline(deadline)) throw new TransferSigningError('session-locked');
    session = {key, accountId, deadline, timer: setTimeout(closeSession, deadline - Date.now())};
    key = undefined;
    self.postMessage({unlocked: true, deadline, record: saved});
  } catch (error) {
    self.postMessage(errorReply(error));
    closeSession();
  } finally {
    request.passphrase = '';
    key?.fill(0);
    opening = false;
  }
}

self.onmessage = async ({data: request}) => {
  if (opening) return;
  if (!session && ['unlock-session', 'restore-session'].includes(request.operation)) return openSession(request);
  const sessionClaim = request.operation === 'session-claim';
  const sessionTransfer = request.operation === 'session-transfer';
  const sessionRepresentativeChange = request.operation === 'session-representative-change';
  if (session || sessionClaim || sessionTransfer || sessionRepresentativeChange) {
    if (!session || Date.now() >= session.deadline || (!sessionClaim && !sessionTransfer && !sessionRepresentativeChange) ||
        request.review?.accountId !== session.accountId) {
      self.postMessage({error: 'session-locked'});
      closeSession();
      return;
    }
    try {
      const sign = sessionClaim ? signReviewedClaim : sessionTransfer ? signReviewedTransfer : signReviewedRepresentativeChange;
      self.postMessage(sign(session.key, request.block, request.workRoot, request.review));
    } catch (error) {
      self.postMessage(errorReply(error));
      closeSession();
    }
    return;
  }
  let key, result;
  try {
    const claim = request.operation === 'claim';
    const representativeChange = request.operation === 'representative-change';
    const validate = claim ? validateClaimTemplate : representativeChange ? validateRepresentativeChangeTemplate : validateTransferTemplate;
    const sign = claim ? signReviewedClaim : representativeChange ? signReviewedRepresentativeChange : signReviewedTransfer;
    validate(request.block, request.workRoot, request.review);
    const unlocking = openWalletKey(request.encryptedKey, request.passphrase, request.review.accountId);
    request.passphrase = '';
    key = await unlocking;
    result = sign(key, request.block, request.workRoot, request.review);
  } catch (error) {
    // Send only a known code, never a crypto exception or any of the inputs.
    result = errorReply(error);
  } finally {
    key?.fill(0);
    request.passphrase = '';
  }
  self.postMessage(result);
  self.close();
};
