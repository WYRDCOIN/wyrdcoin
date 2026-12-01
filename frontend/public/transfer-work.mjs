import {blake2b} from './vendor/wallet-curve.mjs';

export function isWorkThreshold(value) {
  return typeof value === 'string' && /^[0-9a-f]{16}$/i.test(value) && value !== '0000000000000000';
}

// Work v1 hashes an 8-byte little-endian nonce followed by the 32-byte
// root. The 8-byte digest is also interpreted as little-endian.
function workInput(root) {
  if (typeof root !== 'string' || !/^[0-9a-f]{64}$/i.test(root)) throw new Error('Invalid work root');
  const input = new Uint8Array(40);
  for (let i = 0; i < 32; i++) input[8 + i] = parseInt(root.slice(i * 2, i * 2 + 2), 16);
  return input;
}

function difficulty(input) {
  const digest = blake2b(input, {dkLen: 8});
  return new DataView(digest.buffer, digest.byteOffset, digest.byteLength).getBigUint64(0, true);
}

export function workDifficulty(root, work) {
  if (typeof work !== 'string' || !/^[0-9a-f]{16}$/i.test(work)) throw new Error('Invalid work nonce');
  const input = workInput(root);
  new DataView(input.buffer).setBigUint64(0, BigInt(`0x${work}`), true);
  return difficulty(input);
}

// Run the search in a dedicated worker so the page can terminate it at any time.
export function generateTransferWork(root, threshold) {
  if (!isWorkThreshold(threshold)) throw new Error('Invalid work threshold');
  const minimum = BigInt(`0x${threshold}`);
  const input = workInput(root);
  const nonceBytes = new DataView(input.buffer);
  let nonce = 0n;
  do {
    nonceBytes.setBigUint64(0, nonce, true);
    if (difficulty(input) >= minimum) return nonce.toString(16).padStart(16, '0');
    nonce = BigInt.asUintN(64, nonce + 1n);
  } while (nonce !== 0n);
  throw new Error('Work search exhausted');
}
