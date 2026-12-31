// Calls of the API /api/v1. Writes send the CSRF header; errors become
// ApiError with the code and translation key of the server.
export class ApiError extends Error {
  constructor(status, code, message) { super(message); this.status = status; this.code = code; }
}

async function call(method, path, body, headers = {}) {
  const opts = { method, headers: { 'X-Requested-With': 'tickytally', ...headers }, credentials: 'same-origin' };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = typeof body === 'string' ? body : JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch('/api/v1' + path, opts);
  } catch {
    throw new ApiError(0, 'offline', 'err.offline');
  }
  const type = res.headers.get('content-type') || '';
  const data = type.includes('json') ? await res.json() : await res.text();
  if (!res.ok) {
    const e = (data && data.error) || {};
    throw new ApiError(res.status, e.code || 'internal', e.message || 'err.internal');
  }
  return { data, res };
}

export const api = async (...args) => (await call(...args)).data;

/** One page of a list: the entries and how many there are on all pages together. */
export async function getPage(path) {
  const { data, res } = await call('GET', path);
  return { items: data, total: Number(res.headers.get('x-total-count')) };
}

export const get = (p) => api('GET', p);
export const post = (p, b, hd) => api('POST', p, b ?? {}, hd);
export const put = (p, b) => api('PUT', p, b);
export const del = (p) => api('DELETE', p);
