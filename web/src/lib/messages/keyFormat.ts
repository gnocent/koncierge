// The format that a person reads the keys of a topic in, kept in this browser for each cluster and topic. It is a parameter of a
// reading (`key_as`): changing it asks to read again. Every access is guarded: a browser that keeps nothing keeps nothing.
import type { KeyFormat } from '../api';

export const KEY_FORMATS: KeyFormat[] = ['auto', 'text', 'long', 'uuid', 'hex'];
const PREFIX = 'koncierge.messages.keyformat';
const keyOf = (cluster: string, topic: string) => `${PREFIX}|${encodeURIComponent(cluster)}|${encodeURIComponent(topic)}`;

/** The format named by an address or a store: a known one, or none (`auto` is none). */
export const formatOf = (s: string | null | undefined): KeyFormat | '' => (KEY_FORMATS.includes(s as KeyFormat) && s !== 'auto' ? (s as KeyFormat) : '');

/** The format kept for the topic, or none. */
export function keptKeyFormat(cluster: string, topic: string): KeyFormat | '' {
  try {
    return formatOf(localStorage.getItem(keyOf(cluster, topic)));
  } catch {
    return '';
  }
}

/** Keeps the format chosen for the topic (`auto` forgets). */
export function keepKeyFormat(cluster: string, topic: string, f: KeyFormat) {
  try {
    if (f === 'auto') localStorage.removeItem(keyOf(cluster, topic));
    else localStorage.setItem(keyOf(cluster, topic), f);
  } catch {
    /* the browser keeps nothing: the choice lasts as long as the address says it */
  }
}
