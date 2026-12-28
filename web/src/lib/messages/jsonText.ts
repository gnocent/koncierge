// A JSON text cut in pieces to colour it, and laid out again, without ever being parsed: a 64-bit integer stays as written, and a text
// that the server cut or that is broken keeps the rest of it as it is. Pure: no Svelte, no DOM.

export type Kind = 'key' | 'string' | 'number' | 'literal' | 'punct' | 'other' | 'space';

export interface Piece {
  kind: Kind;
  text: string;
}

// A string (closed or cut), white space, punctuation, or a run of anything else up to the next of these.
const PIECE = /("(?:[^"\\]|\\[\s\S])*(?:"|\\?$))|(\s+)|([{}[\],:])|([^"{}[\],:\s]+(?:[^\S\r\n]+[^"{}[\],:\s]+)*)/g;
const NUMBER = /^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/;

/** The pieces of a text, which put end to end give it back. */
export function piecesOf(text: string): Piece[] {
  const out: Piece[] = [];
  let string: Piece | null = null; // the last string, a key if a colon comes next
  for (const [all, quoted, space, punct] of text.matchAll(PIECE)) {
    const kind: Kind = quoted !== undefined ? 'string' : space !== undefined ? 'space' : punct !== undefined ? 'punct' : NUMBER.test(all) ? 'number' : all === 'true' || all === 'false' || all === 'null' ? 'literal' : 'other';
    const piece = { kind, text: all };
    if (all === ':' && string) string.kind = 'key';
    if (kind !== 'space') string = kind === 'string' ? piece : null;
    out.push(piece);
  }
  return out;
}

const SPACE: Piece = { kind: 'space', text: ' ' };
const word = (p: Piece) => p.kind !== 'punct';

/** On one line: the white space between the pieces is replaced by one after « : » and « , ». */
export function oneLine(pieces: Piece[]): Piece[] {
  const out: Piece[] = [];
  let last: Piece | null = null;
  for (const p of pieces) {
    if (p.kind === 'space') continue;
    if (last && (last.text === ':' || last.text === ',' || (word(last) && word(p)))) out.push(SPACE);
    out.push(p);
    last = p;
  }
  return out;
}

/** One line for each field and element, two spaces for each level. */
export function indented(pieces: Piece[]): Piece[] {
  const all = pieces.filter((p) => p.kind !== 'space');
  const out: Piece[] = [];
  let depth = 0;
  const feed = () => out.push({ kind: 'space', text: `\n${'  '.repeat(depth)}` });
  all.forEach((p, i) => {
    const before = all[i - 1];
    const opened = before?.text === '{' || before?.text === '[';
    if (p.kind === 'punct' && (p.text === '}' || p.text === ']')) {
      depth = Math.max(0, depth - 1);
      if (!opened) feed();
    } else if (opened || before?.text === ',') feed();
    else if (before && (before.text === ':' || (word(before) && word(p)))) out.push(SPACE);
    out.push(p);
    if (p.text === '{' || p.text === '[') depth++;
  });
  return out;
}

/** How many rows the pieces take in a box `columns` characters wide, the long lines wrapped. */
export function rowsOf(pieces: Piece[], columns: number): number {
  const wide = Math.max(1, Math.floor(columns));
  return pieces
    .map((p) => p.text)
    .join('')
    .split('\n')
    .reduce((n, line) => n + Math.max(1, Math.ceil(line.length / wide)), 0);
}
