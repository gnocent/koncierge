// The verdict and the five figures at the head of one connector, from its sheet. Pure: the words are given, no Svelte, no DOM, no clock.
// A figure that is not known is a dash, never 0.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { Connector } from '../../lib/api/ecosystem';
import { ageTone, rejectsTip } from '../../lib/connectSay.ts';
import { count, DASH, kilo, per, span, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';
import { idle } from '../connect/frame.ts';

export { idle };

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export interface Top { verdict: Verdict; items: TopItem[] }

export const workerName = (w: string | undefined) => w?.replace(/:8083$/, '');

/** What a sink has not read, over all its topics; null when it is not had. A lag the server does not give for the whole consumer group is not
 *  the sum of what it does give. */
export function unread(c: Connector) {
  const flows = (c.flows ?? []).filter((f) => f.sink?.read).map((f) => f.sink!.lag);
  return c.sink?.read && c.sink.lag === undefined ? null : flows.some((v) => v === undefined) ? (c.sink?.lag ?? null) : (sum(flows) ?? (c.sink?.read ? (c.sink.lag ?? null) : null));
}

/** How late a sink is, by the age of the oldest message it has not read. */
const lateness = (c: Connector) => (c.type === 'sink' ? ageTone(c.sink?.behind_ms ?? c.behind_ms) : null);

/** A connector whose tasks all run: late, not judged (its lag is not read) or well. */
export function pace(c: Connector): 'warn' | 'bad' | 'mute' | 'ok' {
  const late = lateness(c);
  return late === 'warn' || late === 'bad' ? late : c.type === 'sink' && missing(c, late) ? 'mute' : 'ok';
}

/** What keeps a running sink from being judged: its unread are not had, or some wait and their age is not. */
function missing(c: Connector, late = lateness(c)): 'lagUnread' | 'ageUnread' | null {
  const n = unread(c);
  return n === null ? 'lagUnread' : n > 0 && late === null ? 'ageUnread' : null;
}

/** The topics of a source that the server says nobody reads. */
export const nobodyReads = (c: Connector) => (c.type === 'source' ? (c.flows ?? []).filter((f) => f.no_reader).map((f) => f.topic) : []);

/** What to say to do when nothing failed: « nothing » only for a connector that all runs, and for a sink whose lag is read and is none. */
export function quietAdvice(c: Connector) {
  if (c.state === 'PAUSED' || c.state === 'STOPPED') return 'csheet.side.resume';
  if (c.state === 'UNASSIGNED' || c.state === 'RESTARTING' || idle(c)) return 'csheet.side.workers';
  if (c.state !== 'RUNNING') return 'csheet.side.unknown';
  const is = pace(c);
  if (is === 'mute') return `csheet.side.${missing(c)!}` as const;
  if (is !== 'ok') return 'csheet.side.late';
  return nobodyReads(c).length ? 'csheet.side.nobodyReads' : 'csheet.side.nothing';
}

const sum = (values: (number | undefined)[]) => {
  const known = values.filter((v): v is number => v !== undefined);
  return known.length ? known.reduce((n, v) => n + v, 0) : null;
};

/** `past`: the states come from the history. `read`: seconds, the last reading, when the present one is not had. `now`: seconds, the date of the view. `narrow`: the short words, where the long ones would be cut. */
export function topline({ connector: c, now, narrow = false, past = false, read, words }: { connector: Connector; now: number; narrow?: boolean; past?: boolean; read?: number; words: Words }): Top {
  const { t, tn } = words;
  const failed = c.tasks.filter((x) => x.state === 'FAILED');
  const running = c.tasks.filter((x) => x.state === 'RUNNING').length;
  const sink = c.type === 'sink';
  const lost = idle(c);
  // At a past date, a state the history does not hold.
  const unknown = past && (!c.state || c.tasks.some((x) => !x.state));

  // A dash says what is missing, in place of the words that go with a figure.
  const tile = (id: string, valeur: string | null, libelle: string, niveau?: Indicateur['niveau'], missing?: Parameters<typeof t>[0]): TopItem => ({
    id, testid: `connector-top-${id}`, libelle: valeur === null && missing ? t(missing) : libelle, valeur: valeur ?? DASH,
    ...(valeur === null ? { indisponible: true } : niveau ? { niveau } : {}),
  });

  const verdict = (): Verdict => {
    if (failed.length || c.state === 'FAILED') {
      const since = c.failed_since;
      const nom = since === undefined ? t('csheet.top.failed') : t(c.failed_since_at_least ? (narrow ? 'csheet.top.failedAtLeast.short' : 'csheet.top.failedAtLeast') : 'csheet.top.failedSince', { time: when(since / 1000, now) });
      const [one] = failed;
      const where = workerName(one?.worker);
      const texte = !one ? t('csheet.top.itself')
        : failed.length > 1 ? tn('csheet.top.tasksFailed', failed.length)
        : where ? t('csheet.top.taskOn', { id: one.id, worker: where }) : t('csheet.top.task', { id: one.id });
      return { niveau: 'bad', nom, texte };
    }
    if (c.state === 'PAUSED') return { niveau: 'warn', nom: t('csheet.top.paused'), texte: t('csheet.top.nothingPasses') };
    if (c.state === 'STOPPED') return { niveau: 'warn', nom: t('csheet.top.stopped'), texte: t('csheet.top.nothingPasses') };
    if (c.state === 'UNASSIGNED') return { niveau: 'warn', nom: t('csheet.top.unassigned'), texte: t('csheet.top.nothingPasses') };
    if (c.state === 'RESTARTING') return { niveau: 'warn', nom: t('csheet.top.restarting'), texte: '' };
    if (unknown) return { niveau: 'note', nom: t('csheet.top.unknown'), texte: '' };
    if (c.state !== 'RUNNING') return { niveau: 'note', nom: c.state || DASH, texte: '' };
    if (lost) return { niveau: 'warn', nom: t('csheet.top.stalled'), texte: lost.key === 'noTask' ? t('csheet.top.noTask') : tn(`csheet.top.${lost.key}`, lost.n) };
    // What was read before says nothing of now.
    if (read !== undefined) return { niveau: 'note', nom: t('csheet.top.lastRead', { time: when(read, now) }), texte: t('csheet.top.lastReadRunning') };
    // Its tasks run: what it leaves unread is judged as everywhere, and is not « well » when it was not read.
    const is = pace(c);
    if (is === 'warn' || is === 'bad') return { niveau: is, nom: t('csheet.top.late'), texte: t(narrow ? 'csheet.top.oldest.short' : 'csheet.top.oldest', { age: span((c.sink?.behind_ms ?? c.behind_ms ?? 0) / 1000) }) };
    // The history holds the states, never the lag: a past date is judged on its states.
    if (is === 'mute' && !past) return { niveau: 'note', nom: t('csheet.top.running'), texte: t(`csheet.top.${missing(c)!}`) };
    return { niveau: 'ok', nom: t('csheet.top.running'), texte: t('csheet.top.noFailure') };
  };

  const items: TopItem[] = [
    tile('tasks', c.tasks.length && !(past && c.tasks.some((x) => !x.state)) ? tn('csheet.top.tasks', running, { total: count(c.tasks.length) }) : null, t('csheet.top.up'), lost && !past ? 'warn' : undefined, past ? 'csheet.top.tasksUnknown' : 'csheet.top.noTask'),
    // A failure under way that began before the count is not « 0 failure ».
    past
      ? tile('failures', null, t('csheet.top.week'), undefined, 'csheet.top.failuresUnknown')
      : (failed.length || c.state === 'FAILED') && !c.failures_7d
      ? tile('failures', t('csheet.top.ongoing'), t(narrow ? 'csheet.top.noOther.short' : 'csheet.top.noOther'))
      : tile('failures', tn('csheet.top.failures', c.failures_7d), t('csheet.top.week')),
  ];

  if (sink) {
    const lag = unread(c);
    const behind = c.sink?.behind_ms ?? c.behind_ms;
    const tone = ageTone(behind);
    const age = behind === undefined ? t('csheet.top.byGroup') : behind ? t(narrow ? 'csheet.top.oldest.short' : 'csheet.top.oldest', { age: span(behind / 1000) }) : t('csheet.top.upToDate');
    items.push(tile('lag', lag === null ? null : t('csheet.top.unread', { v: lag >= 10_000 ? kilo(lag) : count(lag) }), age, tone === 'warn' || tone === 'bad' ? tone : undefined, 'csheet.top.lagUnknown'));
  }

  const produced = sum((c.flows ?? []).filter((f) => f.read).map((f) => f.rate));
  if (sink) {
    const read = sum((c.flows ?? []).filter((f) => f.sink?.read).map((f) => f.sink!.read_rate));
    // Nothing read is a fault only when something is there to read.
    const none = read === 0;
    items.push(tile('rate', read === null ? null : none ? t('csheet.top.nothingRead') : t('csheet.top.rate', { v: per(read) }), t(narrow ? 'csheet.top.produced.short' : 'csheet.top.produced', { v: produced === null ? DASH : per(produced) }), none && !!produced ? 'bad' : undefined, 'csheet.top.readUnknown'));
  } else {
    items.push(tile('rate', produced === null ? null : t('csheet.top.rate', { v: per(produced) }), t('csheet.top.written'), undefined, 'csheet.top.rateUnknown'));
  }

  if (sink) {
    const q = c.dlq;
    if (q && !q.topic) items.push(tile('dlq', t(narrow ? 'csheet.top.noQueue.short' : 'csheet.top.noQueue'), t(narrow ? 'csheet.top.lost.short' : 'csheet.top.lost')));
    else if (q && q.read && q.exists !== false && !q.stale) items.push({ ...tile('dlq', tn('csheet.top.rejects', q.in_24h), t('csheet.top.day'), q.in_24h ? 'warn' : undefined), bulle: rejectsTip(q, { t }) });
    else items.push(tile('dlq', null, t(q?.exists === false ? 'csheet.top.queueGone' : 'csheet.top.queueUnread')));
  }

  return { verdict: verdict(), items };
}
