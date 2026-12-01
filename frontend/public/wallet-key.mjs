import {argon2idAsync} from './vendor/argon2.mjs';

// Version 1 uses Argon2id v1.3 (RFC 9106's 64 MiB profile) and AES-256-GCM.
// Versioning the entire format keeps KDF cost bounded when opening untrusted blobs.
const VERSION = 1;
const KEY_BYTES = 32;
const SALT_BYTES = 16;
const NONCE_BYTES = 12;
const TAG_BYTES = 16;
const encoder = new TextEncoder();

export class WalletKeyError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

function associatedData(accountId) {
  if (typeof accountId !== 'string' || !/^[A-Za-z0-9_]{1,128}$/.test(accountId)) {
    throw new Error('A canonical public account ID is required.');
  }
  return encoder.encode(`wyrdcoin:wallet-key:v${VERSION}:${accountId}`);
}

function encode(bytes) {
  return btoa(String.fromCharCode(...bytes));
}

function decode(value, size) {
  if (typeof value !== 'string' || value.length !== 4 * Math.ceil(size / 3)) {
    throw new Error('Invalid encrypted wallet key.');
  }
  const bytes = Uint8Array.from(atob(value), character => character.charCodeAt(0));
  if (bytes.length !== size || encode(bytes) !== value) {
    throw new Error('Invalid encrypted wallet key.');
  }
  return bytes;
}

async function deriveKey(passphrase, salt, usage) {
  if (typeof passphrase !== 'string' || !passphrase.length || passphrase.length > 1024) {
    throw new Error('A wallet passphrase is required (up to 1024 UTF-8 bytes).');
  }
  const password = encoder.encode(passphrase);
  let keyBytes;
  try {
    if (password.length > 1024) {
      throw new Error('A wallet passphrase is required (up to 1024 UTF-8 bytes).');
    }
    keyBytes = await argon2idAsync(password, salt, {
      version: 0x13, m: 64 * 1024, t: 3, p: 4, dkLen: KEY_BYTES,
    });
    return await crypto.subtle.importKey('raw', keyBytes, 'AES-GCM', false, [usage]);
  } finally {
    password.fill(0);
    keyBytes?.fill(0);
  }
}

// The caller owns the plaintext input and is responsible for releasing it.
export async function sealWalletKey(signingKey, passphrase, accountId) {
  if (!(signingKey instanceof Uint8Array) || signingKey.length !== KEY_BYTES) {
    throw new Error('Expected a 32-byte signing key.');
  }
  const additionalData = associatedData(accountId);
  const salt = crypto.getRandomValues(new Uint8Array(SALT_BYTES));
  const nonce = crypto.getRandomValues(new Uint8Array(NONCE_BYTES));
  const key = await deriveKey(passphrase, salt, 'encrypt');
  const ciphertext = await crypto.subtle.encrypt({name: 'AES-GCM', iv: nonce, additionalData}, key, signingKey);
  return {version: VERSION, salt: encode(salt), nonce: encode(nonce), ciphertext: encode(new Uint8Array(ciphertext))};
}

// The caller must still derive and check the public account from the result before signing.
export async function openWalletKey(envelope, passphrase, accountId) {
  if (typeof envelope?.version !== 'number') {
    throw new WalletKeyError('invalid-backup', 'Invalid encrypted wallet key.');
  }
  if (envelope.version !== VERSION) {
    throw new WalletKeyError('unsupported-backup', 'Unsupported encrypted wallet key version.');
  }
  let salt, nonce, ciphertext, additionalData;
  try {
    salt = decode(envelope.salt, SALT_BYTES);
    nonce = decode(envelope.nonce, NONCE_BYTES);
    ciphertext = decode(envelope.ciphertext, KEY_BYTES + TAG_BYTES);
    additionalData = associatedData(accountId);
  } catch {
    throw new WalletKeyError('invalid-backup', 'Invalid encrypted wallet key.');
  }
  const key = await deriveKey(passphrase, salt, 'decrypt');
  try {
    return new Uint8Array(await crypto.subtle.decrypt({name: 'AES-GCM', iv: nonce, additionalData}, key, ciphertext));
  } catch (error) {
    if (error.name !== 'OperationError') throw error;
    // Authentication failure cannot distinguish a wrong passphrase from damage.
    throw new WalletKeyError('backup-unlock-failed', 'Could not unlock the wallet key.');
  }
}
