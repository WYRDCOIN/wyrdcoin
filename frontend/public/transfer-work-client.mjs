import {workDifficulty} from './transfer-work.mjs';

export function generateWorkLocally(workRoot, workThreshold, signal) {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const worker = new Worker(new URL('./transfer-work-worker.mjs', import.meta.url), {type: 'module'});
    let finished = false;
    function finish(error, work) {
      if (finished) return;
      finished = true;
      signal.removeEventListener('abort', abort);
      worker.terminate();
      if (error) reject(error);
      else resolve(work);
    }
    const abort = () => finish(signal.reason);
    const fail = () => finish(new Error('Local work generation failed.'));
    signal.addEventListener('abort', abort, {once: true});
    worker.onmessage = ({data}) => {
      if (finished) return;
      try {
        if (workDifficulty(workRoot, data) >= BigInt(`0x${workThreshold}`)) finish(null, data);
        else fail();
      } catch {
        fail();
      }
    };
    worker.onerror = event => {
      event.preventDefault();
      fail();
    };
    worker.onmessageerror = fail;
    try {
      worker.postMessage({workRoot, workThreshold});
    } catch {
      fail();
    }
  });
}
