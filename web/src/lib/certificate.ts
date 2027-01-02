// What a pasted text may send to the server to try a certificate. Pure: the check is made in the browser, before any request.

export type Outgoing =
  | { kind: 'key' } // a private key is in the text: nothing is sent, the field is emptied
  | { kind: 'missing' } // neither a certificate nor a name: refused on the spot
  | { kind: 'trusted' } // the format of OpenSSL with trust settings, that Koncierge does not read: refused, with the way out
  | { kind: 'certificate'; certificate: string } // only the CERTIFICATE blocks
  | { kind: 'name'; name: string };

const maxBlocks = 10;
const maxShortName = 64;
const maxName = 1024;
const minKey = 40; // the shortest key, Ed25519, takes 64 characters on its line: under 40, a word is a name

/** A private key, of whatever kind, anywhere in the text. */
export function hasPrivateKey(text: string): boolean {
  return /PRIVATE KEY/i.test(text);
}

/** Reads a DER length at `at`: where its content starts, or -1. The indefinite length (0x80) is the one that some Java tools write for a PKCS#12. */
function derContent(bytes: string, at: number): number {
  const b = bytes.charCodeAt(at);
  if (Number.isNaN(b)) return -1;
  if (b <= 0x80) return at + 1;
  return b >= 0x81 && b <= 0x83 ? at + 1 + (b & 0x7f) : -1;
}

/** Whether bytes start as the DER of a key does: a sequence, a valid length, then the version of the key (an integer of one byte, 0 to 3) or another sequence (a PKCS#8 that a password encrypts). A word of capitals that only decodes to 0x30 and an integer does not. */
function startsAsKey(bytes: string): boolean {
  if (bytes.charCodeAt(0) !== 0x30) return false;
  const at = derContent(bytes, 1);
  if (at < 0) return false;
  return bytes.charCodeAt(at) === 0x30 || (bytes.charCodeAt(at) === 0x02 && bytes.charCodeAt(at + 1) === 0x01 && bytes.charCodeAt(at + 2) <= 3);
}

/** Whether a text is the body of a key without its header, whole or cut: it decodes, as base64, into what starts the DER of a key or a key of OpenSSH. */
function looksLikeKey(text: string): boolean {
  // A file of properties cuts its lines with a backslash.
  const s = text.replace(/[\s\\]+/g, '').replace(/=+$/, '').replace(/-/g, '+').replace(/_/g, '/');
  if (s.length < minKey || !/^[A-Za-z0-9+/]+$/.test(s)) return false;
  const bytes = atob(s.slice(0, s.length - (s.length % 4)));
  return startsAsKey(bytes) || bytes.startsWith('openssh-key-v1');
}

// What starts the name of a certificate: an attribute that Java knows, or the number that Kafka writes for the others. Any other word
// before a = may be a line of a file of properties, a password included. A second = is the padding of a line of base64.
const attribute = /^(?:CN|OU|O|L|ST|S|C|DC|UID|STREET|EMAILADDRESS|EMAIL|SERIALNUMBER|T|SURNAME|GIVENNAME|INITIALS|GENERATION|DNQ|DNQUALIFIER|(?:OID\.)?\d+(?:\.\d+)+)\s*=\s*[^=\s]/i;

const minHexKey = 40; // a short name of letters and digits only, this long, is a line of a key (64 hexadecimal digits), not a name

function isName(line: string): boolean {
  if (line.includes('\n') || looksLikeKey(line)) return false;
  if (attribute.test(line)) return line.length <= maxName && !line.split(/[,;]/).some((part) => looksLikeKey(part.slice(part.indexOf('=') + 1)));
  return line.length <= maxShortName && !/[+/=]/.test(line) && !(line.length >= minHexKey && /^[A-Za-z0-9]+$/.test(line));
}

/** Whether a body of base64 starts as a certificate does: SEQUENCE, SEQUENCE, then the version (0xA0) or the serial number (0x02). The body of a key does not (0x02 at once, or 0x06 after the second 0x30), nor does a block cut short. */
function startsAsCertificate(body: string): boolean {
  const s = body.replace(/\s+/g, '');
  const head = s.slice(0, 24);
  if (!/^[A-Za-z0-9+/]{24}$/.test(head)) return false; // a = in there is no base64: atob would throw
  const bytes = atob(head);
  if (bytes.charCodeAt(0) !== 0x30) return false;
  const inner = derContent(bytes, 1);
  if (inner < 0 || bytes.charCodeAt(inner) !== 0x30) return false;
  const next = derContent(bytes, inner + 1);
  return next >= 0 && [0xa0, 0x02].includes(bytes.charCodeAt(next));
}

/** The blocks of certificate of a text: between BEGIN and END only base64, no other BEGIN, and a body that starts as a certificate. */
function certificateBlocks(text: string): string[] {
  const out: string[] = [];
  for (const m of text.matchAll(/-----BEGIN CERTIFICATE-----([A-Za-z0-9+/=\s]*)-----END CERTIFICATE-----/g)) if (startsAsCertificate(m[1])) out.push(m[0]);
  return out.slice(0, maxBlocks);
}

/** What to send for a pasted text. */
export function outgoing(text: string): Outgoing {
  if (hasPrivateKey(text)) return { kind: 'key' };
  const lines = text.replace(/\r\n?/g, '\n');
  const blocks = certificateBlocks(lines);
  if (blocks.length) return { kind: 'certificate', certificate: blocks.join('\n') + '\n' };
  const line = lines.trim();
  if (line && isName(line)) return { kind: 'name', name: line };
  return { kind: /-----BEGIN TRUSTED CERTIFICATE-----/.test(lines) ? 'trusted' : 'missing' };
}
