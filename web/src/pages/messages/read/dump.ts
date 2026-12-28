// The hexadecimal dump of the bytes of a message: the lines, the text beside them and the header of the Schema Registry. Pure.
import { hexOf } from '../../../lib/messages/bytes.ts';

/** The bytes of a part drawn at first. */
export const FIRST = 128;
const LINE = 8;
/** The wire format of the registry: the magic byte 0, then the four bytes of the identifier of the schema. */
export const HEADER = 5;

const ascii = (b: Uint8Array) => Array.from(b, (x) => (x >= 0x20 && x < 0x7f ? String.fromCharCode(x) : '.')).join('');

/** The text of the bytes when all of it is printable, so that a key is read as well as dumped. */
export function printable(b: Uint8Array): string | null {
  try {
    const s = new TextDecoder('utf-8', { fatal: true }).decode(b);
    return /^[\x20-\x7e\u00a0-\uffff]*$/.test(s) ? s : null;
  } catch {
    return null;
  }
}

export const schemaIdOf = (b: Uint8Array): number | null => (b.length >= HEADER && b[0] === 0 ? ((b[1] << 24) | (b[2] << 16) | (b[3] << 8) | b[4]) >>> 0 : null);

export interface DumpLine {
  at: string;
  /** The hexadecimal in its parts: the magic byte and the identifier are marked on the first line of a registry value. */
  parts: { text: string; mark?: 'mg' | 'id' }[];
  pad: string;
  text: string;
}

/** The lines of a dump, from the first byte to `upto`. */
export function dumpOf(b: Uint8Array, upto: number): DumpLine[] {
  const out: DumpLine[] = [];
  for (let i = 0; i < Math.min(b.length, upto); i += LINE) {
    const l = b.subarray(i, Math.min(i + LINE, b.length, upto));
    const parts: DumpLine['parts'] =
      i === 0 && schemaIdOf(b) !== null
        ? [{ text: hexOf(l.subarray(0, 1)), mark: 'mg' }, { text: ' ' }, { text: hexOf(l.subarray(1, HEADER)), mark: 'id' }, { text: l.length > HEADER ? ' ' + hexOf(l.subarray(HEADER)) : '' }]
        : [{ text: hexOf(l) }];
    out.push({ at: i.toString(16).padStart(4, '0'), parts, pad: ' '.repeat((LINE - l.length) * 3), text: ascii(l) });
  }
  return out;
}
