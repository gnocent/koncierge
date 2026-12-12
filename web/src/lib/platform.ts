// What the form of a platform access checks before it sends: the same rules as the server (internal/auth/platform.go), said with the line
// they are about. The server stays the judge: what it refuses after this is shown as it says it.

export const MAX_NAME = 64;
/** The characters of a name: it is the target of the lines of its door in the audit trail, read by prefix (a "/" would be a cluster). */
export const NAME_CHARS = /^[A-Za-z0-9._-]+$/;
export const MAX_IPS = 64;

/** A line of a list that is wrong: its number (from 1, counting the empty lines), its text, and why. */
export interface LineError {
  line: number;
  text: string;
  why: 'dn' | 'address' | 'all';
}

/** The lines of a text, trimmed, the empty ones left out; each keeps its number in the text. */
export function lines(text: string): { line: number; text: string }[] {
  return text
    .split('\n')
    .map((v, i) => ({ line: i + 1, text: v.trim() }))
    .filter((l) => l.text !== '');
}

/** A group is named by its DN: `attribute=value` parts, separated by commas that are not escaped. */
export function isDN(s: string): boolean {
  const parts = s.split(/(?<!\\),/);
  return parts.every((p) => /^\s*[A-Za-z0-9.-]+\s*=\s*\S.*$/.test(p));
}

function isV4(s: string): boolean {
  const o = s.split('.');
  return o.length === 4 && o.every((x) => /^(0|[1-9]\d{0,2})$/.test(x) && Number(x) <= 255);
}

function isV6(s: string): boolean {
  if (!/^[0-9a-fA-F:.]+$/.test(s) || !s.includes(':')) return false;
  const halves = s.split('::');
  if (halves.length > 2) return false;
  let count = 0;
  const groups = halves.flatMap((h) => (h === '' ? [] : h.split(':')));
  for (let i = 0; i < groups.length; i++) {
    const g = groups[i];
    if (g.includes('.')) {
      // An IPv4 address ends the address and counts for two groups.
      if (i !== groups.length - 1 || !isV4(g)) return false;
      count += 2;
    } else if (/^[0-9a-fA-F]{1,4}$/.test(g)) count++;
    else return false;
  }
  // A "::" stands for at least one group of zeros; without it all eight are written. Empty groups elsewhere ("1::2:") are not allowed.
  if (halves.length === 2) return count <= 7 && !/(^:[^:])|([^:]:$)/.test(s);
  return count === 8 && !s.startsWith(':') && !s.endsWith(':');
}

/** Why an entry of the addresses is refused, or null: an address or a CIDR prefix, IPv4 or IPv6; a prefix of no bit lets every address in. */
export function addressError(entry: string): 'address' | 'all' | null {
  const [addr, bits, ...rest] = entry.split('/');
  if (rest.length) return 'address';
  const v4 = isV4(addr);
  if (!v4 && !isV6(addr)) return 'address';
  if (bits === undefined) return null;
  if (!/^\d{1,3}$/.test(bits) || Number(bits) > (v4 ? 32 : 128)) return 'address';
  return Number(bits) === 0 ? 'all' : null;
}

/** The lines of the groups that are not a DN. */
export function groupErrors(text: string): LineError[] {
  return lines(text)
    .filter((l) => !isDN(l.text))
    .map((l) => ({ ...l, why: 'dn' as const }));
}

/** The lines of the addresses that are not an address or a prefix, or that allow all. */
export function addressErrors(text: string): LineError[] {
  const out: LineError[] = [];
  for (const l of lines(text)) {
    const why = addressError(l.text);
    if (why) out.push({ ...l, why });
  }
  return out;
}
