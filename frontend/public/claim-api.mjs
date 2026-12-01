import {apiRequest} from './api.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateClaimTemplate} from './wallet-signing.mjs';

function claimPath(accountId) {
  return `/wallet/${encodeURIComponent(accountId)}/claim`;
}

function post(path, body, signal) {
  return apiRequest(path, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body), signal});
}

export async function prepareClaim(accountId, balance, {reference, amount}, signal, expectedPrevious) {
  const prepared = await post(`${claimPath(accountId)}/prepare`, {reference}, signal);
  signal.throwIfAborted();
  const deadline = typeof prepared?.expires_at === 'string' ? Date.parse(prepared.expires_at) : NaN;
  if (typeof prepared?.claim_id !== 'string' || !prepared.claim_id || !Number.isFinite(deadline) ||
      prepared.amount !== amount || !isWorkThreshold(prepared.work_threshold) ||
      (expectedPrevious && prepared.previous?.toUpperCase() !== expectedPrevious.toUpperCase())) {
    throw new Error('Unexpected claim intent.');
  }
  const review = {accountId, reference, amount, balance, previous: prepared.previous, representative: prepared.representative};
  validateClaimTemplate(prepared.block, prepared.work_root, review);
  return {prepared, review, deadline};
}

export async function publishClaim(accountId, claimId, signature, work, signal) {
  const result = await post(claimPath(accountId), {claim_id: claimId, signature, work},
    AbortSignal.any([signal, AbortSignal.timeout(30_000)]));
  signal.throwIfAborted();
  if (typeof result?.hash !== 'string' || !/^[a-f\d]{64}$/i.test(result.hash)) throw new Error('Invalid claim response.');
  return result.hash;
}

export function claimOutcomeUnknown(error) {
  return ![400, 401, 404, 409, 429].includes(error.status);
}
