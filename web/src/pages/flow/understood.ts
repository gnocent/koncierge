// What the server understood of the free text of the end to end axis (`flow.search`), as tokens the person can remove one by one.
// Pure: no Svelte, no DOM.
import type { Flow } from '../../lib/api/flow';

export interface Understood {
  /** The key of the token in the drawer (`read:<id>`). */
  id: string;
  title: string;
  /** The words of the text it stands for, as the server read them (lower case). */
  words: string[];
}

type Say = (key: 'flowp.broker.name' | 'flowp.broker.names' | 'flowp.broker.rackZoom' | 'flowp.broker.hostZoom', vars: Record<string, string>) => string;

type Asked = Pick<Flow, 'asked_rack' | 'asked_host'>;

/** The rack or the machine whose brokers are exactly those asked (the server says so). When they are both, the one that the link named
 *  (`on=host:<name>`), else the rack. */
export function askedPlace(flow: Asked | null | undefined, on?: string | null): { kind: 'rack' | 'host'; name: string } | undefined {
  const { asked_rack: rack, asked_host: host } = flow ?? {};
  if (host && (!rack || on === `host:${host}`)) return { kind: 'host', name: host };
  return rack ? { kind: 'rack', name: rack } : undefined;
}

/** The brokers asked (`list`: their ids, separated by commas), as the screen names them. */
export function brokersSaid(flow: Asked | null | undefined, list: string, say: Say, on?: string | null): string {
  const place = askedPlace(flow, on);
  if (place) return say(`flowp.broker.${place.kind}Zoom`, { name: place.name });
  return list.includes(',') ? say('flowp.broker.names', { list: list.split(',').join(', ') }) : say('flowp.broker.name', { n: list });
}

/** A place (the broker or the brokers of the text, or their rack or machine when they are exactly its own), then each consumer and each connector. */
export function understood(flow: Pick<Flow, 'search'> & Asked, say: Say): Understood[] {
  const s = flow.search;
  if (!s) return [];
  const out: Understood[] = [];
  if (s.places?.length) {
    // The words of a machine are not those of its rack: they say which of the two was meant.
    const { asked_rack: rack, asked_host: host } = flow;
    const holds = (name: string | undefined) => !!name && s.places!.every((w) => name.toLowerCase().includes(w));
    const title = !s.brokers?.length ? s.places.join(' ') : brokersSaid(flow, s.brokers.join(','), say, holds(host) && !holds(rack) ? `host:${host}` : null);
    out.push({ id: 'read:place', title, words: s.places });
  }
  for (const w of s.consumers ?? []) out.push({ id: `read:consumer:${w}`, title: w, words: [w] });
  for (const w of s.connectors ?? []) out.push({ id: `read:connector:${w}`, title: w, words: [w] });
  return out;
}

/** The words of a text as the server cuts them: "broker 3" is one word. */
function cut(text: string): string[] {
  const fields = text.split(/\s+/).filter(Boolean);
  const out: string[] = [];
  for (let i = 0; i < fields.length; i++) {
    if (fields[i].toLowerCase() === 'broker' && /^\d+$/.test(fields[i + 1] ?? '')) out.push(`${fields[i]} ${fields[++i]}`);
    else out.push(fields[i]);
  }
  return out;
}

/** The text without the words given; the others stay as typed. */
export function withoutWords(text: string, words: string[]): string {
  const gone = new Set(words.map((w) => w.toLowerCase()));
  return cut(text)
    .filter((w) => !gone.has(w.toLowerCase()))
    .join(' ');
}
