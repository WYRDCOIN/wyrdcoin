import {blake2b, getPublicKey, sign} from './vendor/wallet-curve.mjs';

const KEY_BYTES = 32;
const CHALLENGE_BYTES = 32;
const ACCOUNT_ALPHABET = '13456789abcdefghijkmnopqrstuwxyz';
const ENROLLMENT_DOMAIN = new TextEncoder().encode('wyrdcoin:wallet-enrollment:v1\0');

function requireSigningKey(key) {
  if (!(key instanceof Uint8Array) || key.length !== KEY_BYTES) {
    throw new Error('Expected a 32-byte signing key.');
  }
}

function encodeAccountBase32(bytes, length) {
  let value = 0n;
  for (const byte of bytes) value = (value << 8n) | BigInt(byte);
  let encoded = '';
  for (let i = 0; i < length; i++) {
    encoded = ACCOUNT_ALPHABET[Number(value & 31n)] + encoded;
    value >>= 5n;
  }
  return encoded;
}

// The caller is responsible for releasing the returned key after use.
export function generateSigningKey() {
  return crypto.getRandomValues(new Uint8Array(KEY_BYTES));
}

export function deriveAccountId(signingKey) {
  requireSigningKey(signingKey);
  const publicKey = getPublicKey(signingKey);
  const checksum = blake2b(publicKey, {dkLen: 5}).reverse();
  return `nano_${encodeAccountBase32(publicKey, 52)}${encodeAccountBase32(checksum, 8)}`;
}

// Sign only the fixed enrollment message, never arbitrary bytes supplied by
// the API. In particular, this cannot sign a bare 32-byte ledger block hash.
export function signEnrollmentChallenge(signingKey, challenge) {
  requireSigningKey(signingKey);
  if (!(challenge instanceof Uint8Array) || challenge.length !== CHALLENGE_BYTES) {
    throw new Error('Expected a 32-byte enrollment challenge.');
  }
  const message = new Uint8Array(ENROLLMENT_DOMAIN.length + CHALLENGE_BYTES);
  message.set(ENROLLMENT_DOMAIN);
  message.set(challenge, ENROLLMENT_DOMAIN.length);
  return sign(message, signingKey);
}
