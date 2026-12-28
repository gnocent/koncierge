// The right column of a Streams application: « Que faire ? » and the object chosen (`lu=<kind>:<key>`). Pure: the words are given.
import type { StreamApp } from '../../lib/api/ecosystem';
import { bytes } from '../../lib/format.ts';
import { count, DASH, kilo, span, when } from '../../lib/groupSay.ts';
import { keepsUp } from '../../lib/groupFacts.ts';
import { bare } from '../../lib/streamsDraw.ts';
import { leftAt, spread, still, viewAt, type Words } from './facts.ts';
import { waiting } from './topology.ts';

export type Kind = 'instance' | 'store' | 'step' | 'rep' | 'src' | 'out';
/** What a click in a drawing chooses: an instance has its own line. */
export type StreamNodeKind = Exclude<Kind, 'instance'>;
export interface Choice { kind: Kind; key: string }
export type Pane = 'activity' | 'summary' | 'members';

const KINDS: Kind[] = ['instance', 'store', 'step', 'rep', 'src', 'out'];
export function parse(lu: string | null): Choice | null {
  const at = lu ? lu.indexOf(':') : -1;
  if (!lu || at < 1) return null;
  const kind = lu.slice(0, at) as Kind;
  return KINDS.includes(kind) ? { kind, key: lu.slice(at + 1) } : null;
}

/** What is shown when nothing is chosen: the instance gone on the members, the store on one copy, else the step behind. */
export function byDefault(app: StreamApp, pane: Pane): Choice | null {
  if (pane === 'members') {
    const items = app.instances?.items ?? [];
    const gone = (app.presence?.instances ?? []).find((p) => !items.some((i) => i.id === p.id));
    const id = gone?.id ?? items[0]?.id;
    return id ? { kind: 'instance', key: id } : null;
  }
  const late = app.findings?.find((f) => f.code === 'behind')?.step;
  const single = app.checks?.find((c) => c.check === 'one_copy');
  const store = app.stores.find((s) => s.changelog === single?.topic);
  if (store && late === undefined) return { kind: 'store', key: store.name };
  const step = late ?? app.subtopologies[0]?.index;
  return step === undefined ? null : { kind: 'step', key: String(step) };
}

export interface Said { text: string; strong: boolean }
export interface Advice { parts: Said[]; /** The group that reads a topic of the application, when the sentence names it. */ group?: string; /** The repartition topic whose rights are to be checked. */ rights?: string }

/** The sentence cut at the names it says, which are written in bold. */
function marked(sentence: string, names: string[]): Said[] {
  const found = [...new Set(names.filter(Boolean))].sort((a, b) => b.length - a.length);
  if (!found.length) return [{ text: sentence, strong: false }];
  const cut = new RegExp(`(${found.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`);
  return sentence.split(cut).filter(Boolean).map((text) => ({ text, strong: found.includes(text) }));
}

/** One paragraph a problem, the gravest first; the problems that go together are said together. */
export function todo(app: StreamApp, { t, tn }: Words): Advice[] {
  const [first, ...rest] = app.findings ?? [];
  if (!first) return [{ parts: marked(t('slist.todo.none'), []) }];
  const name = app.name;
  const say = (f: typeof first): string => {
    const store = () => (f.topic ? bare(f.topic, name, t) : '?');
    switch (f.code) {
      case 'stopped':
        return app.lag_known ? tn('slist.todo.stopped', app.lag, { name, lag: kilo(app.lag) }) : t('slist.todo.stopped.noLag', { name });
      case 'one_copy': {
        const n = app.checks?.find((c) => c.check === 'one_copy' && c.topic === f.topic)?.copies;
        return n ? tn('slist.todo.oneCopy', n, { store: store(), name }) : t('slist.todo.oneCopy.bare', { store: store(), name });
      }
      case 'behind':
        return keepsUp(app.read, app.produced) === false ? t('slist.todo.slower', { name }) : t('slist.todo.behind', { name, d: span(f.value === undefined ? null : f.value / 1000) });
      case 'rising':
        return t('slist.todo.rising', { name, n: f.step ?? 0 });
      case 'instances_left':
        return t('slist.todo.left', { name });
      case 'foreign_reader':
        return t('slist.todo.foreign', { name, group: f.group ?? '' });
      case 'repart_stuck':
        return t('slist.todo.stuck', { name, store: store() });
      case 'not_compacted':
        return t('slist.todo.raw', { name, store: store() });
    }
  };
  const together = ['one_copy', 'repart_stuck', 'foreign_reader'];
  const more = together.includes(first.code) ? rest.filter((f, i) => together.includes(f.code) && f.code !== first.code && rest.findIndex((x) => x.code === f.code) === i) : [];
  return [first, ...more].map((f) => ({
    parts: marked(say(f), [name, f.topic ? bare(f.topic, name, t) : '', f.group ?? '']),
    group: f.code === 'foreign_reader' ? f.group : undefined,
    rights: f.code === 'repart_stuck' ? f.topic : undefined,
  }));
}

export interface Line { label: string; value: string; tone?: 'ok' | 'warn' | 'bad'; /** Wraps instead of being cut. */ whole?: boolean; /** Its bubble. */ title?: string }
export type Way = 'topic' | 'messages' | 'events' | 'alert';
export interface Sheet {
  icon: 'host' | 'cylinder' | 'streams' | 'queue';
  title: string;
  rows: Line[];
  ways: Way[];
  /** The topic the ways lead to. */
  topic?: string;
  /** The changelog of a store that has one copy: the gesture that gives it more is offered. */
  single?: { topic: string; copies: number | null };
  /** The date of the departure (ms), for the events of that time. */
  at?: number;
}

const age = (ms: number | null, lag: number | null, { t }: Words): Line => ({
  label: t('sapp.col.oldest'),
  value: ms !== null && ms >= 60_000 ? span(ms / 1000) : lag === 0 || ms !== null ? t('sapp.life.upToDate') : DASH,
  tone: ms !== null && ms >= 300_000 ? 'bad' : ms !== null && ms >= 60_000 ? 'warn' : undefined,
});
const num = (v: number | null | undefined) => (v === null || v === undefined ? DASH : count(v));

export function detail(app: StreamApp, { kind, key }: Choice, words: Words): Sheet | null {
  const { t, tn } = words;
  const row = (label: Parameters<Words['t']>[0], value: string, tone?: Line['tone']): Line => ({ label: t(label), value, tone });
  if (kind === 'instance') {
    const item = app.instances?.items?.find((i) => i.id === key);
    const history = app.presence?.instances.find((p) => p.id === key);
    if (!item && !history) return null;
    // A drop over 7 days old is told in grey.
    const old = app.instances?.before.state === 'dropped' && !app.instances.before.red;
    const carried = app.instances?.carried?.find((c) => c.id === key);
    const left = item ? undefined : leftAt(app, key);
    const rows = [row('sapp.detail.instance', `…${key.slice(-7)}`), row('sapp.col.state', t(item ? 'sapp.table.here' : 'sapp.table.goneNoDate'), item ? 'ok' : old ? undefined : 'bad')];
    if (item) {
      rows.push(row('sapp.col.threads', count(item.threads.length)), ...item.threads.slice(0, 8).map((x) => ({ label: `…${x.name.slice(-16)}`, value: tn('unit.partitions', x.partitions) })));
    } else {
      if (left) rows.push(row('sapp.detail.until', when(left / 1000, viewAt(app))));
      if (carried) rows.push(row('sapp.detail.held', tn('unit.partitions', carried.read + carried.rep)));
    }
    const excluded = Object.values((app.estimates?.find((e) => e.id === key) ?? app.estimates?.[0])?.excluded ?? {}).reduce((a, b) => a + b, 0);
    if (excluded) rows.push(row('sapp.detail.excluded', count(excluded)));
    const seen = app.restores?.filter((r) => r.receiver.startsWith(key)).sort((a, b) => b.from - a.from) ?? [];
    if (seen.length) rows.push(row('sapp.detail.restores', count(seen.length)));
    // Each with why it was retained or not, the last five.
    rows.push(...seen.slice(0, 5).map((r) => ({ label: when(r.from / 1000, viewAt(app)), value: t(r.verdict === 'kept' ? 'sapp.detail.retained' : (`streams.rest.verdict.${r.verdict}` as never)), whole: true })));
    const est = app.estimates?.find((e) => e.id === key);
    if (est?.rate) {
      const rates = [est.rate, ...(est.others ?? []).slice(0, 5)];
      rows.push({ ...row('sapp.detail.rate', rates.length > 1 ? t('sapp.detail.rates', { a: bytes(Math.min(...rates)), b: bytes(Math.max(...rates)) }) : t('sapp.detail.perSecond', { size: bytes(est.rate) })), whole: true });
    }
    return { icon: 'host', title: item?.host || history?.host || carried?.host || t('sapp.detail.unknownHost'), rows, ways: ['events', 'alert'], at: left };
  }
  if (kind === 'store') {
    const s = app.stores.find((x) => x.name === key);
    if (!s) return null;
    const k = app.kept_state?.stores.find((x) => x.changelog === s.changelog);
    const check = app.checks?.find((c) => c.check === 'one_copy' && c.topic === s.changelog);
    const copies = check ? 1 : (k?.copies ?? null);
    const brokers = check?.brokers?.length ? check.brokers : undefined;
    const raw = app.checks?.some((c) => c.check === 'not_compacted' && c.topic === s.changelog);
    return {
      icon: 'cylinder', title: s.name, topic: s.changelog, ways: ['topic', 'alert'],
      single: check ? { topic: s.changelog, copies: check.copies ?? null } : undefined,
      rows: [
        row('sapp.detail.copies', copies === null ? DASH : check?.copies ? t('sapp.detail.ofCopies', { n: 1, m: check.copies }) : String(copies), check ? 'bad' : undefined),
        row('sapp.detail.size', k?.bytes === null || k?.bytes === undefined ? DASH : bytes(k.bytes)),
        ...(brokers ? [(({ value, title }) => ({ ...row('sapp.detail.spread', value), title }))(spread(brokers, { t, tn }))] : []),
        row('sapp.detail.step', s.approx ? t('sapp.detail.uncertain', { n: s.subtopology }) : String(s.subtopology)),
        ...(raw ? [{ ...row('sapp.detail.compaction', t('sapp.detail.never'), 'warn'), title: t('sapp.detail.never.help') }] : []),
        row('sapp.detail.changelog', s.changelog),
      ],
    };
  }
  if (kind === 'step') {
    const s = app.subtopologies.find((x) => String(x.index) === key);
    if (!s) return null;
    const into = app.repartitions.find((r) => r.to === s.index);
    const stores = app.stores.filter((k) => k.subtopology === s.index);
    const sizes = stores.map((k) => app.kept_state?.stores.find((x) => x.changelog === k.changelog)?.bytes ?? null);
    const total = sizes.every((v) => v !== null) ? bytes(sizes.reduce((n: number, v) => n + v!, 0)) : DASH;
    const { lag, behind_ms } = waiting(app, s.index);
    const oldest = age(behind_ms, lag, words);
    const topic = into?.topic ?? app.sources[0]?.topic;
    return {
      icon: 'streams', title: t('sapp.topo.step', { n: s.index }), topic, ways: topic ? ['topic', 'alert'] : ['alert'],
      rows: [
        row('sapp.col.reads', into ? bare(into.topic, app.name, t) : (app.sources.map((x) => x.topic).join(', ') || DASH)),
        row('sapp.col.lag', lag === null ? DASH : kilo(lag), oldest.tone),
        oldest,
        row('sapp.col.states', stores.length ? t('sapp.detail.states', { n: stores.length, size: total }) : '0'),
        row('sapp.detail.partitions', num(s.partitions)),
      ],
    };
  }
  if (kind === 'out') {
    return app.written.includes(key) ? { icon: 'queue', title: key, topic: key, ways: ['topic', 'messages'], rows: [] } : null;
  }
  const r = kind === 'rep' ? app.repartitions.find((x) => x.topic === key) : undefined;
  const s = kind === 'src' ? app.sources.find((x) => x.topic === key) : undefined;
  const found = r ?? s;
  if (!found) return null;
  const stuck = r ? app.checks?.find((c) => c.check === 'repart_stuck' && c.topic === key) : undefined;
  return {
    icon: 'queue', title: r ? bare(r.topic, app.name, t) : key, topic: key, ways: r ? ['topic', 'messages', 'alert'] : ['topic', 'messages'],
    rows: [
      ...(r ? [row('sapp.detail.between.label', t('sapp.detail.between', { a: r.from, b: r.to }))] : []),
      row('sapp.detail.partitions', num(found.partitions)),
      row('sapp.col.lag', found.lag_known ? num(found.lag) : t('sapp.life.unmeasured')),
      age(found.behind_ms, found.lag_known ? found.lag : null, words),
      ...(stuck ? [row('sapp.detail.purge', still(stuck.since, app, words), 'warn')] : []),
      ...(stuck?.value ? [row('sapp.detail.end', `+ ${bytes(stuck.value)}`)] : []),
      ...(r ? [row('sapp.col.relation', t(r.certain ? 'sapp.table.certain' : 'sapp.table.supposed'))] : []),
    ],
  };
}
