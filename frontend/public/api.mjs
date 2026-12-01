export const sessionEvents = new EventTarget();

export class APIError extends Error {
  constructor(message, {status, cause} = {}) {
    super(message, {cause});
    this.name = 'APIError';
    this.status = status;
  }
}

export async function apiRequest(path, options = {}) {
  let response;
  try {
    response = await fetch(`/api${path}`, {
      ...options,
      credentials: 'same-origin',
      mode: 'same-origin',
      cache: 'no-store',
    });
  } catch (cause) {
    throw new APIError('Could not reach the wallet service.', {cause});
  }

  const {status} = response;
  if (status === 401) {
    sessionEvents.dispatchEvent(new Event('signed-out'));
  }

  const contentType = response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase();
  const isJSON = contentType === 'application/json' || contentType?.endsWith('+json');
  let data = null;
  try {
    const text = (await response.text()).trim();
    if (text) data = isJSON ? JSON.parse(text) : text;
  } catch (cause) {
    if (response.ok) {
      throw new APIError('Could not read the wallet service response.', {status, cause});
    }
    // The status is still useful when a proxy or server sends an unreadable error body.
  }

  if (!response.ok) {
    const detail = isJSON ? data?.message : contentType === 'text/plain' ? data : null;
    const message = typeof detail === 'string' && detail.trim() ? detail : `Request failed (${status}).`;
    throw new APIError(message, {status});
  }

  return data;
}
