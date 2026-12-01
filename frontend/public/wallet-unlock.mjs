export const walletUnlockMs = 7 * 24 * 60 * 60 * 1000;
const storageKey = 'wyrdcoin.wallet-unlock.v1';

export function clearWalletUnlock() {
  try { sessionStorage.removeItem(storageKey); } catch { /* Storage can be blocked. */ }
}

export function saveWalletUnlock(record) {
  try { sessionStorage.setItem(storageKey, JSON.stringify(record)); } catch { /* In-memory unlock still works. */ }
}

export function readWalletUnlock(accountId) {
  try {
    const record = JSON.parse(sessionStorage.getItem(storageKey));
    if (record?.accountId === accountId && validUnlockDeadline(record.deadline)) return record;
  } catch { /* Invalid or unavailable storage. */ }
  clearWalletUnlock();
}

export function validUnlockDeadline(deadline) {
  const now = Date.now();
  return Number.isSafeInteger(deadline) && deadline > now && deadline <= now + walletUnlockMs;
}

// Only the signing worker uses the wrapping key. IndexedDB can persist a
// non-extractable CryptoKey; sessionStorage contains only the sealed unlock.
async function wrappingKey(create) {
  const candidate = create && await crypto.subtle.generateKey({name: 'AES-GCM', length: 256}, false, ['encrypt', 'decrypt']);
  const db = await new Promise((resolve, reject) => {
    const request = indexedDB.open('wyrdcoin-wallet-unlock', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('keys');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
  try {
    return await new Promise((resolve, reject) => {
      const transaction = db.transaction('keys', create ? 'readwrite' : 'readonly');
      const store = transaction.objectStore('keys');
      const request = store.get('wrapping-key');
      let key;
      request.onsuccess = () => {
        key = request.result;
        if (!key && create) store.add(key = candidate, 'wrapping-key');
      };
      transaction.oncomplete = () => resolve(key);
      transaction.onabort = () => reject(transaction.error);
    });
  } finally {
    db.close();
  }
}

const toHex = bytes => Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('');
const fromHex = hex => Uint8Array.from(hex.match(/../g), byte => parseInt(byte, 16));
const algorithm = (iv, accountId, deadline) => ({name: 'AES-GCM', iv,
  additionalData: new TextEncoder().encode(JSON.stringify([accountId, deadline]))});

export async function sealWalletUnlock(key, accountId, deadline) {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ciphertext = await crypto.subtle.encrypt(algorithm(iv, accountId, deadline), await wrappingKey(true), key);
  return {accountId, deadline, iv: toHex(iv), ciphertext: toHex(new Uint8Array(ciphertext))};
}

export async function openWalletUnlock(record, accountId) {
  if (record?.accountId !== accountId || !validUnlockDeadline(record.deadline) ||
      !/^[0-9a-f]{24}$/.test(record.iv) || !/^[0-9a-f]{96}$/.test(record.ciphertext)) {
    throw new Error('Invalid saved unlock.');
  }
  const {iv, deadline, ciphertext} = record;
  return new Uint8Array(await crypto.subtle.decrypt(algorithm(fromHex(iv), accountId, deadline),
    await wrappingKey(false), fromHex(ciphertext)));
}
