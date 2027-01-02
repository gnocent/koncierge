// Why a connection failed, in the kinds of the broker lines: the server says it, else it is read from the cause.
// TLS is read before SASL, as the server does: a certificate error that names a machine « sasl-… » is not the account.
export function failKind(c: { kind?: string; cause?: string }): string {
  if (c.kind) return c.kind;
  const low = (c.cause ?? '').toLowerCase();
  if (/tls|x509|certificate/.test(low)) return 'tls';
  if (/sasl|authenticat/.test(low)) return 'sasl';
  if (/refused/.test(low)) return 'refused';
  if (/no such host|no route to host|network is unreachable/.test(low)) return 'unreachable';
  if (/timeout|timed out|deadline/.test(low)) return 'timeout';
  return 'other';
}
