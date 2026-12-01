import {openWalletKey, WalletKeyError} from './wallet-key.mjs';
import {signReviewedTransfer, TransferSigningError, validateTransferTemplate} from './wallet-signing.mjs';

// One attempt per worker. No unlocked key is cached or sent back to the page.
self.onmessage = async ({data: request}) => {
  let key, result;
  try {
    validateTransferTemplate(request.block, request.workRoot, request.review);
    const unlocking = openWalletKey(request.encryptedKey, request.passphrase, request.review.accountId);
    request.passphrase = '';
    key = await unlocking;
    result = signReviewedTransfer(key, request.block, request.workRoot, request.review);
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
