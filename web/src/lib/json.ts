// Colours JSON without building HTML: a message is untrusted content, it only
// ever reaches the page as text nodes.

export interface Token {
  text: string;
  kind: 'key' | 'string' | 'number' | 'word' | 'plain';
}

const TOKENS = /("(?:\\.|[^"\\])*")(\s*:)?|\b(?:true|false|null)\b|-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b/g;

export function jsonTokens(text: string): Token[] {
  const out: Token[] = [];
  let last = 0;
  for (const m of text.matchAll(TOKENS)) {
    if (m.index > last) out.push({ text: text.slice(last, m.index), kind: 'plain' });
    if (m[1] !== undefined) {
      out.push({ text: m[1], kind: m[2] ? 'key' : 'string' });
      if (m[2]) out.push({ text: m[2], kind: 'plain' });
    } else {
      out.push({ text: m[0], kind: /^[tfn]/.test(m[0]) ? 'word' : 'number' });
    }
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push({ text: text.slice(last), kind: 'plain' });
  return out;
}

/** The value on one line, for the list. */
export const oneLine = (text: string): string => text.replace(/\s*\n\s*/g, ' ').slice(0, 300);

export interface MarkedToken extends Token {
  /** The path of the masked field this token is the value of (`value.a.b`). */
  masked?: string;
}

/**
 * The tokens of a JSON text, with the ones that are the value of a masked field
 * flagged: the server has already hidden the text, the paths say where. A path is
 * `value`, then the keys down to the field; an array on the way adds nothing.
 */
export function markedTokens(text: string, paths: ReadonlySet<string>): MarkedToken[] {
  const stack: { arr: boolean; key: string }[] = [];
  return jsonTokens(text).map((tk): MarkedToken => {
    if (tk.kind === 'plain') {
      for (const c of tk.text) {
        if (c === '{' || c === '[') stack.push({ arr: c === '[', key: '' });
        else if (c === '}' || c === ']') stack.pop();
      }
      return tk;
    }
    if (tk.kind === 'key') {
      const top = stack[stack.length - 1];
      if (top) {
        try {
          top.key = JSON.parse(tk.text) as string;
        } catch {
          top.key = tk.text;
        }
      }
      return tk;
    }
    const path = ['value', ...stack.filter((e) => !e.arr).map((e) => e.key)].join('.');
    return paths.has(path) ? { ...tk, masked: path } : tk;
  });
}
