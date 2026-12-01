import {openWalletKey, WalletKeyError} from './wallet-key.mjs';
import {signReviewedClaim, signReviewedTransfer, TransferSigningError, validateClaimTemplate, validateTransferTemplate} from './wallet-signing.mjs';

// One attempt per worker. No unlocked key is cached or sent back to the page.
self.onmessage = async ({data: request}) => {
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
    result = {error: error instanceof WalletKeyError || error instanceof TransferSigningError
      ? error.code : 'signing-failed'};
  } finally {
    key?.fill(0);
    request.passphrase = '';
  }
  self.postMessage(result);
  self.close();
};
