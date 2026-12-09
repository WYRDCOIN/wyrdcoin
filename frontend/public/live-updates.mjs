// Authenticated live wallet updates over a same-origin WebSocket.
// The server contract is documented in backend/docs/api.md: the endpoint
// pushes a snapshot, then balance and pending-request deltas, and accepts no
// application messages from clients. The client is a read-only consumer that
// reconnects after any disconnect and treats the next snapshot as
// authoritative.

const isRawAmount = value => typeof value === 'string' && /^\d+$/.test(value);
const isAccountId = value => typeof value === 'string' && /^[a-z0-9_-]{1,128}$/i.test(value);
const isTimestamp = value => typeof value === 'string' && Number.isFinite(Date.parse(value));

function parseFunds(value) {
  if (!value || typeof value !== 'object' || !isAccountId(value.id) ||
      !isRawAmount(value.balance) || !isRawAmount(value.incoming) || !isRawAmount(value.total)) {
    return null;
  }
  return {id: value.id, balance: value.balance, incoming: value.incoming, total: value.total};
}

function parsePendingItem(value) {
  if (!value || typeof value !== 'object' || !isRawAmount(value.amount) || !isTimestamp(value.expires_at)) {
    return null;
  }
  if (value.type === 'transfer') {
    if (!isAccountId(value.account) || !isAccountId(value.recipient)) return null;
    return {type: 'transfer', account: value.account, recipient: value.recipient,
      amount: value.amount, expiresAt: value.expires_at};
  }
  if (value.type === 'claim') {
    if (!isAccountId(value.account) || !isAccountId(value.source_reference)) return null;
    return {type: 'claim', account: value.account, source: value.source_reference,
      amount: value.amount, expiresAt: value.expires_at};
  }
  return null;
}

function parsePending(value) {
  if (!Array.isArray(value)) return null;
  const pending = [];
  for (const item of value) {
    const parsed = parsePendingItem(item);
    if (!parsed) return null;
    pending.push(parsed);
  }
  return pending;
}

// parseLiveUpdate validates one server message and normalizes it. It returns
// null for malformed or unexpected payloads so callers can ignore them.
export function parseLiveUpdate(data) {
  let message;
  try {
    message = typeof data === 'string' ? JSON.parse(data) : data;
  } catch {
    return null;
  }
  if (!message || typeof message !== 'object') return null;
  switch (message.type) {
    case 'snapshot': {
      const balance = parseFunds(message.balance);
      const pending = parsePending(message.pending);
      return balance && pending ? {type: 'snapshot', balance, pending} : null;
    }
    case 'balance': {
      const balance = parseFunds(message.balance);
      return balance ? {type: 'balance', balance} : null;
    }
    case 'pending': {
      const pending = parsePending(message.pending);
      return pending ? {type: 'pending', pending} : null;
    }
    case 'error':
      return typeof message.message === 'string' ? {type: 'error', message: message.message} : null;
    default:
      return null;
  }
}

// createLiveUpdates manages one connection to the live-update endpoint.
// onStatus receives 'connected', 'reconnecting', or 'unavailable' as the
// connection state changes; 'unavailable' means this browser cannot open the
// socket at all, so the page keeps working without live updates.
export function createLiveUpdates({
  url = '/api/ws',
  impl = globalThis.WebSocket,
  onMessage = () => {},
  onStatus = () => {},
  minReconnectMs = 1000,
  maxReconnectMs = 30000,
} = {}) {
  let socket, attempt, timer, stopped = true;

  function schedule() {
    const delay = Math.min(minReconnectMs * 2 ** attempt, maxReconnectMs);
    attempt += 1;
    onStatus('reconnecting');
    timer = setTimeout(open, delay);
  }

  function open() {
    timer = undefined;
    if (stopped) return;
    if (typeof impl !== 'function') {
      onStatus('unavailable');
      return;
    }
    let next;
    try {
      next = new impl(url);
    } catch {
      schedule();
      return;
    }
    socket = next;
    next.onopen = () => {
      attempt = 0;
      onStatus('connected');
    };
    next.onmessage = event => {
      const update = parseLiveUpdate(event?.data);
      if (update && socket === next && !stopped) onMessage(update);
    };
    next.onclose = () => {
      if (socket !== next) return;
      socket = undefined;
      if (!stopped) schedule();
    };
    // The server pings and the browser answers automatically; error handling
    // lives in onclose because the browser always fires it after an error.
    next.onerror = () => {};
  }

  return {
    start() {
      if (!stopped) return;
      stopped = false;
      attempt = 0;
      open();
    },
    stop() {
      stopped = true;
      attempt = 0;
      clearTimeout(timer);
      timer = undefined;
      const current = socket;
      socket = undefined;
      if (current) {
        current.onopen = current.onmessage = current.onclose = current.onerror = null;
        current.close();
      }
    },
  };
}