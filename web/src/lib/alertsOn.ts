// The alerts of one object: what an address asks for (`on=broker:3`, or a topic and the consumer groups that read it), and whether an
// alert is about it. Pure: no DOM, no router.
import { objectOf } from './alertKinds.ts';

export type OnKind = 'topic' | 'group' | 'broker' | 'host' | 'rack' | 'connector';
export interface On {
  kind: OnKind;
  name: string;
}

const KINDS: string[] = ['topic', 'group', 'broker', 'host', 'rack', 'connector'];
// A name may hold a comma: it is written escaped, so that a comma always stands between two objects.
const written = (name: string) => name.replace(/[%,]/g, encodeURIComponent);
function plain(name: string): string {
  try {
    return decodeURIComponent(name);
  } catch {
    return name; // typed by hand
  }
}

export function parseOn(v: string | null): On[] {
  return (v ?? '').split(',').flatMap((one) => {
    const cut = one.indexOf(':');
    const [kind, name] = [one.slice(0, cut).trim(), plain(one.slice(cut + 1).trim())];
    return cut > 0 && name && KINDS.includes(kind) ? [{ kind: kind as OnKind, name }] : [];
  });
}

export const onParam = (list: On[]): string => list.map((o) => `${o.kind}:${written(o.name)}`).join(',');

/** What an alert says of its object, live, over a period or in the lanes of the events. */
export interface Alerted {
  kind: string;
  subject?: string;
  object?: { kind: string; name?: string };
  items?: string[];
  /** The objects asked for that the server found the alert to be about: it reads all its objects, `items` being cut. */
  about?: string[];
}

/**
 * Whether the alert is about the object. The names it lists are those of the objects of its kind: a disk that fills lists brokers by
 * their number, which is no topic; a broker out of the ISR is its subject and lists the topics it holds. A topic and a consumer
 * group may bear the same name: an alert says nothing of the one by naming the other (the alerts of the groups list groups,
 * those of the topics and of the brokers list topics, as `diag.ItemsOf` says).
 */
export function about(a: Alerted, o: On): boolean {
  if (o.kind === 'topic' || o.kind === 'group') {
    const of = objectOf(a.kind) ?? a.object?.kind;
    if (o.kind === 'topic' ? of === 'group' : of === 'topic' || of === 'broker') return false;
  }
  const names = [a.subject, a.object?.name, ...(a.items ?? [])].filter((n): n is string => !!n);
  if (o.kind === 'host') return names.some((n) => n === o.name || n.startsWith(`${o.name} `) || n.startsWith(`${o.name}:`));
  if (o.kind === 'broker') {
    if (a.object?.kind === 'broker') return a.object.name === o.name || a.subject === o.name;
    const lists = objectOf(a.kind) === 'broker' || !a.object || a.object.kind === 'cluster';
    return lists && (a.items ?? []).includes(o.name);
  }
  const numbered = a.object?.kind === 'broker' ? [a.object.name, a.subject] : objectOf(a.kind) === 'broker' || a.object?.kind === 'cluster' ? names.filter((n) => /^\d+$/.test(n)) : [];
  return names.some((n) => n === o.name && !numbered.includes(n));
}

/** Whether the alert is about one of the objects; true when none is asked for. */
export const aboutAny = (a: Alerted, on: On[]): boolean => !on.length || on.some((o) => a.about?.includes(onParam([o])) || about(a, o));
