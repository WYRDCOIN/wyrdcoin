import {generateTransferWork} from './transfer-work.mjs';

self.onmessage = event => {
  try {
    const {workRoot, workThreshold} = event.data;
    self.postMessage(generateTransferWork(workRoot, workThreshold));
  } catch {
    self.postMessage(null);
  }
};
