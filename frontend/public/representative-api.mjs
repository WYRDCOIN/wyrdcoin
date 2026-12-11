import {apiRequest} from './api.mjs';
import {isWorkThreshold} from './transfer-work.mjs';
import {validateRecipient, validateRepresentativeChangeTemplate} from './wallet-signing.mjs';

const hash = value => typeof value === 'string' && /^[\da-f]{64}$/i.test(value);

function representativePath(accountId) {
  return `/wallet/${encodeURIComponent(accountId)}/representative`;
}

function post(path, body, signal) {
  return apiRequest(path, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body), signal});
}

export async function fetchRepresentativeStatus(accountId, signal) {
  const status = await apiRequest(`${representativePath(accountId)}/status`, {signal});
  signal.throwIfAborted();
  if (typeof status?.open !== 'boolean' || typeof status?.is_default !== 'boolean') {
    throw new Error('Unexpected representative status.');
  }
  if (status.open) validateRecipient(status.current_representative);
  else if (status.current_representative != null) throw new Error('Unexpected representative status.');
  if (status.default_representative) validateRecipient(status.default_representative);
  return status;
}

export async function prepareRepresentativeChange(accountId, status, signal) {
  const representative = status?.default_representative;
  validateRecipient(representative);
  const prepared = await post(`${representativePath(accountId)}/prepare`, {representative}, signal);
  signal.throwIfAborted();
  const deadline = typeof prepared?.expires_at === 'string' ? Date.parse(prepared.expires_at) : NaN;
  const block = prepared?.block;
  if (typeof prepared?.change_id !== 'string' || !prepared.change_id || !Number.isFinite(deadline) ||
      deadline <= Date.now() || !hash(prepared?.work_root) || !isWorkThreshold(prepared?.work_threshold) ||
      prepared.previous_representative !== status.current_representative || prepared.representative !== representative ||
      block?.account !== accountId || block?.previous?.toUpperCase() !== prepared.work_root.toUpperCase()) {
    throw new Error('Unexpected representative change intent.');
  }
  const review = {
    accountId,
    frontier: block.previous,
    balance: block.balance,
    previousRepresentative: status.current_representative,
    representative,
  };
  validateRepresentativeChangeTemplate(block, prepared.work_root, review);
  return {prepared, review, deadline};
}

export async function publishRepresentativeChange(accountId, changeId, signature, work, signal) {
  const result = await post(representativePath(accountId), {change_id: changeId, signature, work},
    AbortSignal.any([signal, AbortSignal.timeout(30_000)]));
  signal.throwIfAborted();
  if (!hash(result?.hash)) throw new Error('Invalid representative change response.');
  return result.hash;
}

export function representativeChangeOutcomeUnknown(error) {
  return ![400, 401, 404, 409, 429].includes(error.status);
}
