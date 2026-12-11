import {blake2b, getPublicKey, sign} from './vendor/wallet-curve.mjs';

const KEY_BYTES = 32;
const CHALLENGE_BYTES = 32;
const ACCOUNT_ALPHABET = '13456789abcdefghijkmnopqrstuwxyz';
const ENROLLMENT_DOMAIN = new TextEncoder().encode('wyrdcoin:wallet-enrollment:v1\0');
const MAX_BALANCE = (1n << 128n) - 1n;
const BLOCK_FIELDS = ['type', 'subtype', 'account', 'previous', 'representative', 'balance'];
const ZERO_PREVIOUS = '0'.repeat(64);
const isHash = value => typeof value === 'string' && value.length === 64 && /^[\da-f]{64}$/i.test(value);
const fromHex = value => Uint8Array.from(value.match(/../g), byte => parseInt(byte, 16));
const toHex = bytes => Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('').toUpperCase();

function hasBlockShape(block, subtype, linkField) {
  return block && Object.keys(block).length === BLOCK_FIELDS.length + 1 &&
    BLOCK_FIELDS.every(field => Object.hasOwn(block, field)) && Object.hasOwn(block, linkField) &&
    block.type === 'state' && block.subtype === subtype;
}

export class TransferSigningError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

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

function encodeAccount(publicKey) {
  const checksum = blake2b(publicKey, {dkLen: 5}).reverse();
  return `wyrd_${encodeAccountBase32(publicKey, 52)}${encodeAccountBase32(checksum, 8)}`;
}

function decodeAccount(account) {
  if (typeof account !== 'string' || !/^wyrd_[13][13456789abcdefghijkmnopqrstuwxyz]{59}$/.test(account)) {
    throw new TransferSigningError('invalid-template', 'Invalid transfer account.');
  }
  const payload = account.slice(account.indexOf('_') + 1);
  let value = 0n;
  for (const character of payload.slice(0, 52)) {
    value = (value << 5n) | BigInt(ACCOUNT_ALPHABET.indexOf(character));
  }
  const publicKey = bigEndian(value, KEY_BYTES);
  if (encodeAccount(publicKey) !== account) {
    throw new TransferSigningError('invalid-template', 'Invalid transfer account checksum.');
  }
  return publicKey;
}

function bigEndian(value, length) {
  const bytes = new Uint8Array(length);
  for (let i = length - 1; i >= 0; i--) {
    bytes[i] = Number(value & 255n);
    value >>= 8n;
  }
  return bytes;
}

function rawAmount(value) {
  const decimal = typeof value === 'string' && /^\d+$/.test(value) && value.replace(/^0+(?=\d)/, '');
  if (!decimal || decimal.length > 39 || BigInt(decimal) > MAX_BALANCE) {
    throw new TransferSigningError('invalid-template', 'Invalid transfer balance or amount.');
  }
  return BigInt(decimal);
}

function transferHash(block, workRoot, {accountId, recipient, amount, balance}) {
  if (!hasBlockShape(block, 'send', 'link_as_account')) {
    throw new TransferSigningError('invalid-template', 'Expected an unsigned transfer template.');
  }
  if (block.account !== accountId) {
    throw new TransferSigningError('sender-mismatch', 'Transfer sender does not match the review.');
  }
  if (block.link_as_account !== recipient) {
    throw new TransferSigningError('recipient-mismatch', 'Transfer recipient does not match the review.');
  }
  if (typeof block.previous !== 'string' || !/^[\da-f]{64}$/i.test(block.previous) ||
      /^0+$/.test(block.previous) || typeof workRoot !== 'string' ||
      block.previous.toUpperCase() !== workRoot.toUpperCase()) {
    throw new TransferSigningError('invalid-template', 'Invalid transfer frontier.');
  }
  const nextBalance = rawAmount(block.balance);
  const reviewedAmount = rawAmount(amount);
  if (reviewedAmount === 0n || rawAmount(balance) - nextBalance !== reviewedAmount) {
    throw new TransferSigningError('amount-mismatch', 'Transfer balance does not match the reviewed amount.');
  }

  return stateBlockHash(block, nextBalance, decodeAccount(block.link_as_account));
}

function stateBlockHash(block, nextBalance, link) {
  // The last field is a destination public key for sends and a source hash for claims.
  const message = new Uint8Array(176);
  message[31] = 6;
  message.set(decodeAccount(block.account), 32);
  message.set(fromHex(block.previous), 64);
  message.set(decodeAccount(block.representative), 96);
  message.set(bigEndian(nextBalance, 16), 128);
  message.set(link, 144);
  return blake2b(message, {dkLen: 32});
}

export function validateRecipient(account) {
  decodeAccount(account);
}

export function validateTransferTemplate(block, workRoot, review) {
  transferHash(block, workRoot, review);
}

export function signReviewedTransfer(signingKey, block, workRoot, review) {
  if (deriveAccountId(signingKey) !== review.accountId) {
    throw new TransferSigningError('key-mismatch', 'Signing key does not match the sender.');
  }
  return toHex(sign(transferHash(block, workRoot, review), signingKey));
}

function claimHash(block, workRoot, {accountId, reference, amount, balance, previous, representative}) {
  if (!hasBlockShape(block, 'receive', 'link') || block.account !== accountId ||
      !isHash(reference) || reference === ZERO_PREVIOUS || !isHash(block.link) ||
      block.link.toUpperCase() !== reference.toUpperCase() || !isHash(previous) ||
      !isHash(block.previous) || block.previous.toUpperCase() !== previous.toUpperCase() ||
      block.representative !== representative || !isHash(workRoot)) {
    throw new TransferSigningError('invalid-template', 'Claim details do not match the review.');
  }
  const publicKey = decodeAccount(accountId);
  const currentBalance = rawAmount(balance);
  const incoming = rawAmount(amount);
  const nextBalance = rawAmount(block.balance);
  if (incoming === 0n || nextBalance !== currentBalance + incoming) {
    throw new TransferSigningError('amount-mismatch', 'Claim balance does not match the reviewed amount.');
  }
  const opening = previous === ZERO_PREVIOUS;
  const expectedRoot = opening ? toHex(publicKey) : previous.toUpperCase();
  if (workRoot.toUpperCase() !== expectedRoot || (opening && currentBalance !== 0n)) {
    throw new TransferSigningError('invalid-template', 'Invalid claim work root or opening state.');
  }
  return stateBlockHash(block, nextBalance, fromHex(block.link));
}

export function validateClaimTemplate(block, workRoot, review) {
  claimHash(block, workRoot, review);
}

export function signReviewedClaim(signingKey, block, workRoot, review) {
  if (deriveAccountId(signingKey) !== review.accountId) {
    throw new TransferSigningError('key-mismatch', 'Signing key does not match the claim recipient.');
  }
  return toHex(sign(claimHash(block, workRoot, review), signingKey));
}

function representativeChangeHash(block, workRoot, {accountId, frontier, balance, previousRepresentative, representative}) {
  if (!hasBlockShape(block, 'change', 'link') || block.account !== accountId ||
      !isHash(frontier) || !isHash(block.previous) || block.previous.toUpperCase() !== frontier.toUpperCase() ||
      typeof workRoot !== 'string' || workRoot.toUpperCase() !== frontier.toUpperCase() ||
      !isHash(block.link) || block.link.toUpperCase() !== ZERO_PREVIOUS ||
      block.representative !== representative || previousRepresentative === representative) {
    throw new TransferSigningError('invalid-template', 'Representative change details do not match the review.');
  }
  decodeAccount(previousRepresentative);
  const nextBalance = rawAmount(block.balance);
  if (nextBalance !== rawAmount(balance)) {
    throw new TransferSigningError('amount-mismatch', 'Representative change must preserve the account balance.');
  }
  return stateBlockHash(block, nextBalance, fromHex(block.link));
}

export function validateRepresentativeChangeTemplate(block, workRoot, review) {
  representativeChangeHash(block, workRoot, review);
}

export function signReviewedRepresentativeChange(signingKey, block, workRoot, review) {
  if (deriveAccountId(signingKey) !== review.accountId) {
    throw new TransferSigningError('key-mismatch', 'Signing key does not match the account.');
  }
  return toHex(sign(representativeChangeHash(block, workRoot, review), signingKey));
}

// The caller is responsible for releasing the returned key after use.
export function generateSigningKey() {
  return crypto.getRandomValues(new Uint8Array(KEY_BYTES));
}

export function deriveAccountId(signingKey) {
  requireSigningKey(signingKey);
  return encodeAccount(getPublicKey(signingKey));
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
