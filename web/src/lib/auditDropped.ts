// What a channel removed took with it, in one sentence. Pure: the words are given, no Svelte, no DOM.
import type { Key, PluralKey } from './i18n';

/** The words the sentence needs: the screen gives its own, the tests theirs. */
export interface DroppedWords {
  t: (key: Key, vars?: Record<string, string | number>) => string;
  tn: (key: PluralKey, n: number, vars?: Record<string, string | number>) => string;
  /** The name of what a message was about: an alert, an event or the gesture of an approval, by its phase. */
  name: (phase: string, kind: string) => string;
  /** The channel as the screen of the channels names it, never its identifier. */
  channel: (id: string) => string;
  num: (n: number) => string;
}

/** The objects a message names, at most this many. */
export const OBJECTS_SHOWN = 3;

interface Message {
  phase?: string;
  kind?: string;
  subject?: string;
  items?: string[];
  /** How many objects the message had, when the journal kept the first ones only. */
  total?: number;
}

/** « 3 notifications perdues avec le canal Webhook des alertes : Broker perdu 5 · Topic supprimé (a, b, c…) et 2 de plus ». */
export function droppedSaid(d: Record<string, unknown>, w: DroppedWords): string {
  const messages = (Array.isArray(d.messages) ? d.messages : []) as Message[];
  const list = messages.map((m) => {
    const name = w.name(String(m.phase ?? ''), String(m.kind ?? ''));
    if (m.subject) return `${name} ${m.subject}`;
    const items = m.items ?? [];
    if (!items.length) return name;
    return `${name} (${items.slice(0, OBJECTS_SHOWN).join(', ')}${Math.max(m.total ?? 0, items.length) > Math.min(items.length, OBJECTS_SHOWN) ? '…' : ''})`;
  });
  const more = Number(d.more ?? 0);
  let said = list.join(' · ');
  if (more > 0) said += `${said ? ' ' : ''}${w.t('audit.d.alertDroppedMore', { n: w.num(more) })}`;
  return w.tn('audit.d.alertDropped', Number(d.n ?? messages.length), { channel: w.channel(String(d.channel ?? '')), list: said });
}
