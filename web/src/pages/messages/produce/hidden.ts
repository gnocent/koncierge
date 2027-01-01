const encoder = new TextEncoder();

/**
 * The call of a production as shown: each key, each value and each header value, once non-empty, is replaced by
 * `say(bytes)`. Names of headers, topic, schemas and fingerprint stay. The copy keeps the full text.
 */
export function withoutContent(call: string, say: (n: number) => string): string {
  const hide = (s: unknown) => (typeof s === 'string' && s !== '' ? say(encoder.encode(s).length) : s);
  const body = JSON.parse(call) as { messages?: { key?: unknown; value?: unknown; headers?: Record<string, unknown> }[] };
  for (const m of body.messages ?? []) {
    if ('key' in m) m.key = hide(m.key);
    if ('value' in m) m.value = hide(m.value);
    if (m.headers) m.headers = Object.fromEntries(Object.entries(m.headers).map(([k, v]) => [k, hide(v)]));
  }
  return JSON.stringify(body, null, 2);
}
