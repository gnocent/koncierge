// « Filtrer sur »: a block of the filters written from a value of a message on screen. The message detail asks, the form takes it, and the
// reading waits for « Lire ». The path of a field is the one the server reads (keys cut at the dots, objects only: no array element).
import { LIMITS, newBlock, type Block, type On, type Op } from './where';

export interface Scalar {
  path: string;
  /** The value as the filter takes it: the text of a string (unescaped), the written text of a number (never rewritten), a boolean. */
  text: string;
  /** What it is, to show it as the JSON does: a string is quoted. */
  quoted: boolean;
}

/** A number as it is written in the JSON (`1.10`, `12345678901234567890`): what `String()` of the parsed number would alter. */
class Raw {
  constructor(readonly source: string) {}
}

const MAX_FIELDS = 12;
const MAX_DEPTH = 4;

/** The scalar fields of a JSON object, in reading order, as far as the filter can name them (no dot in a key, no array on the way). */
export function scalarFields(text: string): Scalar[] {
  let root: unknown;
  try {
    // The source text of a number comes with the reviver where the engine gives it; elsewhere only a safe integer is offered.
    root = JSON.parse(text, (_k, v, ctx?: { source?: string }) => (typeof v === 'number' && typeof ctx?.source === 'string' ? new Raw(ctx.source) : v));
  } catch {
    return [];
  }
  const out: Scalar[] = [];
  const walk = (v: unknown, path: string[]) => {
    if (out.length >= MAX_FIELDS || !v || typeof v !== 'object' || Array.isArray(v)) return;
    for (const [k, x] of Object.entries(v as Record<string, unknown>)) {
      if (out.length >= MAX_FIELDS) return;
      if (!k.trim() || k.includes('.')) continue;
      const p = [...path, k];
      if (typeof x === 'string' || typeof x === 'number' || typeof x === 'boolean' || x instanceof Raw) {
        if (typeof x === 'number' && !Number.isSafeInteger(x)) continue;
        const s = x instanceof Raw ? x.source : String(x);
        if (s.trim() && s.length <= LIMITS.value && p.join('.').length <= LIMITS.path) out.push({ path: p.join('.'), text: s, quoted: typeof x === 'string' });
      } else if (p.length < MAX_DEPTH) walk(x, p);
    }
  };
  walk(root, []);
  return out;
}

/** The block for « Filtrer sur » (equals) or « Exclure » (differs) from a key, a field of the value or a header. */
export function blockFrom(on: Extract<On, 'key' | 'field' | 'header'>, name: string, value: string, op: Extract<Op, 'eq' | 'ne'> = 'eq'): Block {
  return { ...newBlock(on), op, name: on === 'key' ? '' : name, value };
}

/** True when the block is in the form (added, or already there), false when the form is full. */
type Taker = (b: Block) => boolean;
let taker: Taker | undefined;

/** The form of the reading takes the blocks asked from a message; it lets go when it leaves. */
export function takeFilterBlocks(fn: Taker): () => void {
  taker = fn;
  return () => {
    if (taker === fn) taker = undefined;
  };
}

/** Asks the form for a block. False when no form is there to take it, or when it is full. */
export function askFilterBlock(b: Block): boolean {
  return taker ? taker(b) : false;
}
