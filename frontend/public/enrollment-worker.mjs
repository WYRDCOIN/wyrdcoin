import {openWalletKey, sealWalletKey} from './wallet-key.mjs';
import {deriveAccountId, generateSigningKey, signEnrollmentChallenge} from './wallet-signing.mjs';

// This worker is terminated after one operation. Only public values and the
// encrypted backup are returned to the page; it never receives a plaintext key.
self.onmessage = async ({data: {passphrase, challenge}}) => {
  let signingKey, reopened;
  try {
    const challengeBytes = Uint8Array.from(atob(challenge), character => character.charCodeAt(0));
    signingKey = generateSigningKey();
    const accountId = deriveAccountId(signingKey);
    const encryptedKey = await sealWalletKey(signingKey, passphrase, accountId);
    reopened = await openWalletKey(encryptedKey, passphrase, accountId);
    if (deriveAccountId(reopened) !== accountId) throw new Error('Wallet key backup did not match.');
    const proof = btoa(String.fromCharCode(...signEnrollmentChallenge(signingKey, challengeBytes)));
    self.postMessage({account_id: accountId, challenge, proof, encrypted_key: encryptedKey});
  } catch {
    self.postMessage(null);
  } finally {
    signingKey?.fill(0);
    reopened?.fill(0);
  }
};
