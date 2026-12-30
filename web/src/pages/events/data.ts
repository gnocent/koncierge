// What the frieze of lanes is given on the Events screen, out of the answer of `/chronicle/lanes`. Pure: the words are given, no Svelte,
// no DOM, no clock.
import type { Cell, Focus, LanesData, Mark } from '../../components/lanes/types';
import type { LanesRead } from '../../lib/api/chronicle';
import { gestureWords } from '../../lib/gestureWords.ts';
import { hour, span, when } from '../../lib/groupSay.ts';
import type { tk as tkType } from '../../lib/i18n';
import { gesturesWhy, type Words } from './top.ts';

export interface LaneWords extends Words { tk: typeof tkType }

/** What an operation is called: a restart nobody declared, a job by the action it carries out, the others by their kind. A code that has
 * no words is not written as it comes. */
export function operationName(o: { source: string; kind?: string }, { t, tk }: LaneWords): string {
  if (o.source === 'seen') return t('evb.seen');
  return o.source === 'job' ? tk(`journal.action.${o.kind}`, {}, t('marks.kind.job')) : tk(`operation.kind.${o.kind}`, {}, t('marks.kind.operation'));
}

/** What an alert is called: a rule of the cluster by its own name, the others by what they watch. */
export const alertName = (x: LanesRead['alerts'][number], tk: LaneWords['tk']): string =>
  x.kind === 'rule_crossed' ? x.alert.slice(x.alert.indexOf(':') + 1) : tk(`alerts.kind.${x.kind}`, {}, x.kind);

/** The signs of the legend: those of the links and of the gestures that the frieze shows. The levels have theirs on their filters. */
export function signsOf(data: LanesData, moment: LanesRead['moment']): ('established' | 'time' | 'gesture')[] {
  const cause = moment?.at === undefined ? undefined : moment;
  const tied = (tie: string) => data.lanes.alerts.items.some((m) => m.tie === tie);
  const signs = [
    ['established', tied('established') || !!cause?.partitions],
    ['time', tied('time') || !!cause?.groups?.length],
    ['gesture', data.lanes.gestures.items.some((m) => !m.note)],
  ] as const;
  return signs.filter(([, drawn]) => drawn).map(([sign]) => sign);
}

// The row of the events where an alert on each kind of object stands.
const ROWS: Record<string, string> = { broker: 'brokers', machine: 'brokers', rack: 'brokers', partition: 'partitions', group: 'groups', topic: 'topics', connector: 'connect', subject: 'schema' };

/** `now`: the date of the view. */
export function lanesData(a: LanesRead, now: number, past: boolean, words: LaneWords): LanesData {
  const { t, tn, tk } = words;
  const at = (ms: number) => when(ms / 1000, now / 1000);
  const m = a.moment;

  let focus: Focus | undefined;
  if (m) {
    const window = { from: a.focus?.from ?? m.from, to: a.focus?.to ?? m.to };
    if (m.at === undefined) focus = { ...window, kind: 'span', id: 'cause', at: window.from, icon: 'events', title: '', sub: '', tone: 'info' };
    else {
      const time = hour(m.at / 1000);
      const broker = m.brokers?.[0];
      const brokers = m.kind === 'brokers';
      const alert = a.alerts.find((x) => x.id === m.episodes?.[0]);
      const own = ROWS[alert?.object.kind ?? ''];
      focus = {
        ...window,
        row: m.kind !== 'alert' ? undefined : a.events.kinds.some((k) => k.kind === own) ? own : 'alerts',
        kind: 'cause',
        id: 'cause',
        at: m.at,
        end: m.end,
        icon: broker !== undefined ? 'broker' : m.kind === 'alert' ? 'bell' : 'events',
        title: m.machine && (m.brokers?.length ?? 0) > 1 ? m.machine : broker !== undefined ? `broker ${broker}` : alert ? alertName(alert, tk) : t('evb.cause.partitions'),
        sub: t(brokers ? 'evb.cause.stops' : m.kind === 'disk' ? 'evb.cause.disk' : 'evb.cause.at', { time }),
        words: brokers && m.end !== undefined ? t('evb.cause.down', { d: span((m.end - m.at) / 1000) }) : undefined,
        back: m.end === undefined ? undefined : t('evb.cause.back', { time: hour(m.end / 1000) }),
        beyond: m.end === undefined ? undefined : t('evb.cause.beyond', { time: hour(m.end / 1000) }),
        tone: m.level === 'severe' ? 'bad' : m.level === 'warn' ? 'warn' : 'info',
      };
    }
  }

  const causes = new Set(m?.episodes ?? []);
  const alerts: Mark[] = a.alerts.map((x) => {
    const kind = alertName(x, tk);
    const n = x.objects?.length ?? 0;
    const on = n > 1 ? tn(x.object.kind === 'group' ? 'evb.alert.groups' : 'evb.alert.objects', n) : x.object.name;
    const text = on ? `${kind} · ${on}` : kind;
    // What opened on the cause hangs from it, as what follows one of those does.
    const tie = m?.at === undefined ? undefined : causes.has(x.id) ? 'established' : x.follows && causes.has(x.follows.episode) ? x.follows.how : undefined;
    return {
      id: `alert:${x.id}`,
      at: x.from,
      to: x.to,
      open: !x.to,
      tone: x.severity === 'severe' ? 'bad' : x.severity === 'warn' ? 'warn' : 'info',
      text,
      short: kind,
      title: `${text}, ${at(x.from)}`,
      group: { key: x.kind === 'rule_crossed' ? x.alert : x.kind, many: (count: number) => `${count} × ${kind}` },
      tie,
      taken: x.taken,
    };
  });

  const operations: Mark[] = a.operations.map((o) => {
    const seen = o.source === 'seen';
    const kind = operationName(o, words);
    const where = o.brokers.length ? `, broker ${o.brokers.join(', ')}` : '';
    const text = `${kind}${where}`;
    return {
      id: `operation:${o.id}`,
      at: o.from,
      to: o.to,
      open: !o.to && o.state !== 'programmed',
      tone: 'grey',
      look: seen ? 'seen' : o.state === 'cancelled' ? 'cancelled' : undefined,
      text,
      short: kind,
      tight: seen ? `${t('evb.seen.tight')}${where}` : undefined,
      title: `${text}, ${at(o.from)}${o.by ? `, ${o.by}` : ''}`,
    };
  });

  const g = a.gestures;
  const gestures: Mark[] = [
    ...(g?.items ?? []).map((x): Mark => {
      const action = gestureWords(x.action, tk, x);
      const text = `${x.actor} ${action}`;
      return {
        id: `gesture:${x.id || x.change_id}`,
        at: x.ts,
        tone: x.unsure ? 'warn' : x.failed || x.nature === 'denied' || x.nature === 'failed' ? 'refused' : x.nature === 'read' ? 'read' : x.off ? 'off' : 'person',
        text,
        short: action,
        title: `${text}${x.target ? ` ${x.target}` : ''}, ${at(x.ts)}`,
        row: x.actor,
      };
    }),
    ...(a.notes ?? []).map((n): Mark => ({ id: `note:${n.id}`, at: n.from, tone: 'grey', note: true, text: n.text, title: `${n.text}, ${n.author}, ${at(n.from)}` })),
  ];

  const cells = (list: [number, number, number, number, number][], step: number): Cell[] => list.map(([at, n, expected, warn, bad]) => ({ at, step, n, expected, warn, bad }));
  // One column of the lane adds up the kinds.
  const summed = (all: Cell[]): Cell[] => {
    const by = new Map<number, Cell>();
    for (const c of all) {
      const s = by.get(c.at);
      if (!s) by.set(c.at, { ...c });
      else {
        s.n += c.n;
        s.expected! += c.expected!;
        s.warn! += c.warn!;
        s.bad! += c.bad!;
      }
    }
    return [...by.values()];
  };
  const step = a.focus?.step_ms ?? a.step_ms;
  const acts = (list: [number, number, number, number, number?][] | undefined, width: number): Cell[] => (list ?? []).map(([at, n, failed, denied, warn = 0]) => ({ at, step: width, n, bad: failed + denied, ...(warn ? { warn } : {}) }));

  return {
    from: a.from,
    to: a.to,
    now,
    past,
    gaps: a.gaps,
    focus,
    lanes: {
      alerts: { total: a.alerts.length, items: alerts },
      events: { total: a.events.total, items: [], cells: summed(a.events.kinds.flatMap((k) => cells(k.cells, a.step_ms))), inner: summed(a.events.kinds.flatMap((k) => cells(k.inner ?? [], step))) },
      operations: { total: a.operations.length, items: operations },
      gestures: { total: g?.total ?? null, why: gesturesWhy(a, words), items: gestures, cells: acts(g?.cells, a.step_ms), inner: acts(g?.inner, step) },
    },
  };
}
