import {ed25519} from '@noble/curves/ed25519.js';
import {eddsa} from '@noble/curves/abstract/edwards.js';
import {blake2b} from '@noble/hashes/blake2.js';

// The ledger uses Ed25519's curve and scalar clamping, but BLAKE2b-512
// in place of SHA-512. Keep this variant private to the wallet adapter.
const {getPublicKey, sign, verify} = eddsa(ed25519.Point, blake2b, {
  adjustScalarBytes(bytes) {
    bytes[0] &= 248;
    bytes[31] &= 127;
    bytes[31] |= 64;
    return bytes;
  },
  zip215: false,
});

export {blake2b, getPublicKey, sign, verify};
