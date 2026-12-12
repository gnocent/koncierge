// The search in what a result holds: the text as the screen shows it (masked where a rule hides it), never anything the server did not send.
import type { Message } from '../api';

/** The text of a message that a search looks in: its key, its value and its headers, lower case. */
const haystack = (m: Message) => [m.key.text, m.value.text, ...Object.values(m.headers ?? {})].join('\n').toLowerCase();

/** The positions of the messages that hold the text, ignoring the case; none for an empty text. */
export function messagesHolding(items: Message[], text: string): number[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return [];
  const out: number[] = [];
  items.forEach((m, i) => {
    if (haystack(m).includes(needle)) out.push(i);
  });
  return out;
}

/** The positions of a text in another, ignoring the case, without overlap: where the search in a value jumps from one to the next. */
export function occurrences(value: string, text: string): number[] {
  const needle = text.toLowerCase();
  if (!needle) return [];
  const hay = value.toLowerCase();
  const out: number[] = [];
  for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + needle.length)) out.push(at);
  return out;
}
