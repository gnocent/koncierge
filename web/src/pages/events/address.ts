// The address of the Events screen: what it says, and the older ones it still understands. Pure: no Svelte, no DOM.

export type Sev = 'severe' | 'warn' | 'info' | 'expected';
const SEVS: Sev[] = ['severe', 'warn', 'info', 'expected'];

export interface EventsAddress {
  view: 'drawing' | 'table';
  /** Ms: the frame alone, nothing is chosen by it. */
  moment?: number;
  /** What is chosen, as the frieze names it: `alert:12`, `operation:d3`, `gesture:88`, `note:4`, `event:<ts>:<type>[:exact]`. */
  chosen?: string;
  sev: Sev[];
  /** Keys of `eventKinds`. */
  kinds: string[];
  q: string;
  subject: string;
}

/** The parameters to change so that an older address reads as today's; undefined when there is none. */
export function translate(q: URLSearchParams): Record<string, string | undefined> | undefined {
  const patch: Record<string, string | undefined> = {};
  if (q.get('as') === 'list') patch.as = 'table';
  const level = q.get('level');
  if (level !== null) {
    patch.level = undefined;
    if (!q.has('sev') && (level === 'warn' || level === 'severe')) patch.sev = level === 'warn' ? 'severe,warn' : 'severe';
  }
  return Object.keys(patch).length ? patch : undefined;
}

const words = (v: string | null) => (v ?? '').split(',').filter(Boolean);

export function readAddress(q: URLSearchParams): EventsAddress {
  const moment = Number(q.get('moment'));
  const ev = q.get('ev');
  const sel = q.get('sel');
  return {
    view: q.get('as') === 'table' ? 'table' : 'drawing',
    moment: moment > 0 ? moment : undefined,
    chosen: ev ? `event:${ev}` : sel && /^(cause$|(alert|operation|gesture|note):.)/.test(sel) ? sel : undefined,
    sev: words(q.get('sev')).filter((s): s is Sev => (SEVS as string[]).includes(s)),
    kinds: words(q.get('kind')),
    q: q.get('q') ?? '',
    subject: q.get('subject') ?? '',
  };
}

/** The parameters of a choice (null: none): a group of events is `ev`, anything else `sel`, never both. */
export function choose(id: string | null): { ev: string | undefined; sel: string | undefined } {
  const ev = id?.startsWith('event:') ? id.slice('event:'.length) : undefined;
  return { ev, sel: ev ? undefined : (id ?? undefined) };
}

/** What the groups of events are asked for. `sev` are the levels as they are shown, `expected` among them, not the stored gravity. */
export function groupQuery(a: { kinds: string[]; sev: Sev[] }, types: (kind: string) => string[], subject: string, q: string) {
  return { subject: subject || undefined, types: a.kinds.flatMap(types).join(',') || undefined, sev: a.sev.join(',') || undefined, q: q || undefined };
}
