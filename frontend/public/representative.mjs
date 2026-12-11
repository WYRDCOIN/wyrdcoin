import {copy} from './copy.mjs';
import {fetchRepresentativeStatus, prepareRepresentativeChange, publishRepresentativeChange, representativeChangeOutcomeUnknown} from './representative-api.mjs';
import {generateWorkLocally} from './transfer-work-client.mjs';

export function createRepresentativeView({section, button, current, status, claimQueue, api = {
  fetchStatus: fetchRepresentativeStatus,
  prepare: prepareRepresentativeChange,
  publish: publishRepresentativeChange,
  generateWork: generateWorkLocally,
}}) {
  let accountId, representativeStatus, controller, running = false, submitted = false;

  async function refresh() {
    controller?.abort();
    const request = controller = new AbortController();
    section.hidden = true;
    button.hidden = true;
    button.disabled = true;
    current.textContent = '';
    if (!accountId || submitted) return;
    try {
      const result = await api.fetchStatus(accountId, request.signal);
      if (request.signal.aborted || request !== controller) return;
      representativeStatus = result;
      if (!result.open || !result.default_representative || result.is_default ||
          result.current_representative === result.default_representative) return;
      current.textContent = copy.representativeCurrent(result.current_representative, result.default_representative);
      section.hidden = false;
      button.hidden = false;
      button.disabled = false;
    } catch (error) {
      if (request.signal.aborted || error.status === 401) return;
      current.textContent = '';
      status.textContent = '';
      section.hidden = true;
    }
  }

  async function delegate() {
    if (running || !accountId || !representativeStatus || button.disabled) return;
    running = true;
    button.disabled = true;
    status.textContent = copy.preparingRepresentativeChange;
    let publishing = false;
    try {
      const hash = await claimQueue.withWallet(button, async ({accountId: activeAccount, signer, signal}) => {
        if (activeAccount !== accountId) throw new Error('Wallet account changed.');
        const {prepared, review, deadline} = await api.prepare(accountId, representativeStatus, signal);
        signal.throwIfAborted();
        const timed = AbortSignal.any([signal, AbortSignal.timeout(Math.max(0, Math.min(deadline - Date.now(), 2_147_483_647)))]);
        status.textContent = copy.generatingRepresentativeWork;
        const work = await api.generateWork(prepared.work_root, prepared.work_threshold, timed);
        timed.throwIfAborted();
        if (Date.now() >= deadline) throw new Error('Representative change expired.');
        status.textContent = copy.signingRepresentativeChange;
        const signature = await signer.signRepresentativeChange(prepared.block, prepared.work_root, review);
        timed.throwIfAborted();
        if (Date.now() >= deadline) throw new Error('Representative change expired.');
        publishing = true;
        status.textContent = copy.submittingRepresentativeChange;
        return api.publish(accountId, prepared.change_id, signature, work, signal);
      }, {title: copy.unlockWalletToDelegate, actionLabel: copy.delegateToDefaultRepresentative});
      if (hash) {
        submitted = true;
        button.hidden = true;
        status.textContent = copy.representativeChangeSubmitted(hash);
      } else {
        button.disabled = false;
        status.textContent = '';
      }
    } catch (error) {
      if (publishing && representativeChangeOutcomeUnknown(error)) {
        submitted = true;
        button.hidden = true;
        status.textContent = copy.representativeChangeOutcomeUnknown;
      } else {
        button.disabled = false;
        status.textContent = error.status === 409 ? copy.representativeChangeStale : copy.representativeChangeFailed;
      }
    } finally {
      running = false;
      status.focus?.();
    }
  }

  button.addEventListener('click', delegate);
  return {
    setAccount(id) {
      accountId = id;
      representativeStatus = undefined;
      submitted = false;
      status.textContent = '';
      void refresh();
    },
    reset() {
      accountId = undefined;
      representativeStatus = undefined;
      submitted = false;
      controller?.abort();
      controller = undefined;
      section.hidden = button.hidden = true;
      button.disabled = true;
      current.textContent = status.textContent = '';
    },
    refresh,
  };
}
