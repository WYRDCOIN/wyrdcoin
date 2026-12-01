import {openWalletKey, WalletKeyError} from './wallet-key.mjs';
import {deriveAccountId, signReviewedClaim, signReviewedTransfer, TransferSigningError, validateClaimTemplate, validateTransferTemplate} from './wallet-signing.mjs';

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
    const {accountId, encryptedKey} = request;
    const unlocking = openWalletKey(encryptedKey, request.passphrase, accountId);
    request.passphrase = '';
    key = await unlocking;
    if (deriveAccountId(key) !== accountId) throw new TransferSigningError('key-mismatch');
    const absoluteMs = 120_000;
    session = {key, accountId, deadline: Date.now() + absoluteMs, timer: setTimeout(closeSession, absoluteMs)};
    key = undefined;
    self.postMessage({unlocked: true});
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
  if (!session && request.operation === 'unlock-session') return openSession(request);
  const sessionClaim = request.operation === 'session-claim';
  const sessionTransfer = request.operation === 'session-transfer';
  if (session || sessionClaim || sessionTransfer) {
    if (!session || Date.now() >= session.deadline || (!sessionClaim && !sessionTransfer) ||
        request.review?.accountId !== session.accountId) {
      self.postMessage({error: 'session-locked'});
      closeSession();
      return;
    }
    try {
      const sign = sessionClaim ? signReviewedClaim : signReviewedTransfer;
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
    const validate = claim ? validateClaimTemplate : validateTransferTemplate;
    const sign = claim ? signReviewedClaim : signReviewedTransfer;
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
