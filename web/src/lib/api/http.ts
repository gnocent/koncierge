// Transport of the koncierge REST API: errors, the session token, GET, state-changing requests and streams.
import { t } from '../i18n';

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    /** The JSON body of the error as the server wrote it, for what the code adds (the settings say who saved meanwhile, where an error is). */
    public body?: Record<string, unknown>,
  ) {
    super(message);
  }
}

type Params = Record<string, string | number | boolean | string[] | undefined | null>;

export function query(params: Params): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (Array.isArray(v)) v.forEach((x) => q.append(k, x));
    else if (v !== undefined && v !== null && v !== '') q.set(k, String(v));
  }
  const s = q.toString();
  return s ? `?${s}` : '';
}

/** The code of the answer 503 of the routes that read, tail, export or write messages, and of the actions, while the masking rules are not in force (the server started in repair mode). */
export const MASKING_UNAVAILABLE = 'masking_unavailable';

// Called on 401 (session expired): the app shows the login screen.
let onUnauthorized: () => void = () => {};

export function setUnauthorizedHandler(f: () => void) {
  onUnauthorized = f;
}

// CSRF token of the session, sent with every state-changing request.
let csrfToken = '';

export function setCSRF(token: string) {
  csrfToken = token;
}

async function fail(res: Response): Promise<never> {
  if (res.status === 401) onUnauthorized();
  let code = 'http', msg = res.statusText;
  let detail: Record<string, unknown> | undefined;
  try {
    const body = await res.json();
    code = body.code ?? code;
    msg = body.error ?? msg;
    // One sentence, in the language of the screen, for every place that shows the message of an error: the one of the server is English.
    if (code === MASKING_UNAVAILABLE) msg = t('masking.closed');
    if (body && typeof body === 'object') detail = body;
  } catch {
    /* not JSON */
  }
  throw new ApiError(res.status, code, msg, detail);
}

export async function get<T>(path: string, params: Params = {}, signal?: AbortSignal): Promise<T> {
  const res = await fetch(`/api/v1${path}${query(params)}`, {
    signal,
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
  });
  if (!res.ok) await fail(res);
  return (await res.json()) as T;
}

/** Sends a state-changing request (PUT, POST, DELETE) with the CSRF token; the server refuses those without a JSON content type or the X-Requested-With header. */
export async function send<T>(method: 'PUT' | 'POST' | 'DELETE', path: string, body?: unknown, params: Params = {}): Promise<T> {
  const res = await fetch(`/api/v1${path}${query(params)}`, {
    method,
    credentials: 'same-origin',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json', 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrfToken },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) await fail(res);
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** A POST whose answer is a text (a page to keep), not JSON. */
export async function sendText(method: 'POST', path: string, body?: unknown): Promise<string> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrfToken },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) await fail(res);
  return res.text();
}

/** A POST whose answer streams, one JSON value per line: each one goes to onLine as it comes. */
export async function stream(path: string, body: unknown, onLine: (v: unknown) => void, signal?: AbortSignal): Promise<void> {
  const res = await fetch(`/api/v1${path}`, {
    method: 'POST',
    signal,
    credentials: 'same-origin',
    headers: { Accept: 'application/x-ndjson', 'Content-Type': 'application/json', 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrfToken },
    body: JSON.stringify(body),
  });
  if (!res.ok) await fail(res);
  if (!res.body) return;
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let rest = '';
  for (;;) {
    const { done, value } = await reader.read();
    rest += decoder.decode(value, { stream: !done });
    const lines = rest.split('\n');
    rest = lines.pop() ?? '';
    for (const line of lines) if (line.trim()) onLine(JSON.parse(line));
    if (done) break;
  }
  if (rest.trim()) onLine(JSON.parse(rest));
}

export const put = <T>(path: string, body?: unknown, params: Params = {}) => send<T>('PUT', path, body, params);

export const post = <T>(path: string, body?: unknown, params: Params = {}) => send<T>('POST', path, body, params);

export const enc = encodeURIComponent;

/** A POST of a raw body (an audio file) with its own content type; the answer is JSON. */
export async function sendBlob<T>(path: string, body: Blob | Uint8Array, contentType: string, params: Params = {}): Promise<T> {
  const res = await fetch(`/api/v1${path}${query(params)}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Accept: 'application/json', 'Content-Type': contentType, 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrfToken },
    body: body as BodyInit,
  });
  if (!res.ok) await fail(res);
  return (await res.json()) as T;
}

/** A POST of a JSON body whose answer is a sound (or any file): the blob, its type checked by the caller. */
export async function sendForBlob(path: string, body: unknown, signal?: AbortSignal): Promise<Blob> {
  const res = await fetch(`/api/v1${path}`, {
    method: 'POST',
    signal,
    credentials: 'same-origin',
    headers: { Accept: 'audio/*', 'Content-Type': 'application/json', 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrfToken },
    body: JSON.stringify(body),
  });
  if (!res.ok) await fail(res);
  return res.blob();
}
