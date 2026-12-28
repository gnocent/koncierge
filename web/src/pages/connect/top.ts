// The verdict and the figures at the head of the list of the connectors, from the totals of every Connect cluster: no filter, sort or page
// changes them. Pure: the words are given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The
// address each figure leads to is that of the page.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { ConnectCluster, ConnectTotals } from '../../lib/api/ecosystem';
import { ageTone } from '../../lib/connectSay.ts';
import { count, DASH, kilo, span, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface Top {
  verdict: Verdict;
  items: TopItem[];
  /** The pill of the header: the level of the verdict, and its words but for the counts of the failed and the silent ones. */
  pill: { niveau: Indicateur['niveau'] & string; texte: string };
  /** Nothing amber, red or unknown: only then may the advice say « nothing ». */
  calm: boolean;
  /** « 1 sur 3 » of each axis of the drawing. */
  axes: { connector: string; worker: string };
}

/** Under this the lag is written whole. */
const BIG = 10_000;

/** How late the sinks of the list are, by the worst age of what they have not read; null when none is, or none runs. */
export function lateOf(totals: ConnectTotals): 'warn' | 'bad' | null {
  const tone = totals.running ? ageTone(totals.behind_ms ?? totals.worst?.behind_ms) : null;
  return tone === 'ok' ? null : tone;
}

/** `now`: seconds, the date of the view; `read`: that of the reading, when the last one failed; `narrow`: the short words, the long ones in the bubble, where these would be cut. */
export function topline({ totals, clusters, now, narrow = false, past = false, read, words }: { totals: ConnectTotals; clusters: ConnectCluster[]; now: number; narrow?: boolean; past?: boolean; read?: number; words: Words }): Top {
  const { t, tn } = words;
  const failed = totals.failed?.n ?? 0;
  const empty = totals.no_task ?? 0;
  // A first reading under way is not a silence.
  const mute = clusters.filter((c) => !c.reachable && !c.reading);
  const reading = clusters.length > 0 && clusters.every((c) => c.reading);

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, testid: `connect-top-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why, niveau: undefined } : {}),
  });

  const verdict = (): Verdict => {
    const [first] = mute;
    if (first) {
      return {
        niveau: 'bad',
        nom: first.at ? t('clist.top.muteSince', { name: first.name, time: when(first.at / 1000, now) }) : t('clist.top.mute', { name: first.name }),
        texte: failed ? tn('clist.top.alsoFailed', failed) : t(first.at ? 'clist.top.lastReading' : 'clist.top.neverRead'),
      };
    }
    if (totals.failed) {
      const { name, since, since_at_least } = totals.failed;
      const texte = failed === 1 && since !== undefined
        ? t(since_at_least ? 'clist.top.failedAtLeast' : 'clist.top.failedSince', { name, time: when(since / 1000, now) })
        : t('clist.top.stopped');
      return { niveau: 'bad', nom: tn('clist.top.failed', failed, { total: count(totals.connectors) }), texte };
    }
    if (!totals.connectors) return { niveau: 'mute', nom: t('clist.top.none'), texte: '' };
    const { running, paused, unassigned = 0, restarting = 0 } = totals;
    // Green is for what is read now; a known red is said before any amber.
    const late = past || read !== undefined ? null : lateOf(totals);
    const lateSaid = (niveau: 'warn' | 'bad'): Verdict => ({ niveau, nom: t('csheet.top.late'), texte: t(narrow ? 'csheet.top.oldest.short' : 'csheet.top.oldest', { age: span((totals.behind_ms ?? totals.worst?.behind_ms ?? 0) / 1000) }) });
    if (late === 'bad') return lateSaid(late);
    if (unassigned || restarting) {
      const nom = unassigned ? tn('clist.top.lostConnectors', unassigned) : tn('clist.top.againConnectors', restarting);
      return { niveau: 'warn', nom, texte: unassigned && restarting ? tn('clist.top.againConnectors', restarting) : t('clist.top.noFailure') };
    }
    // The totals count as running a connector that has no task.
    if (empty) return { niveau: 'warn', nom: tn('clist.top.emptyConnectors', empty), texte: t('clist.top.noFailure') };
    if (!running) {
      const nom = paused === totals.connectors ? tn('clist.top.allPaused', paused) : t('clist.top.noneRunning');
      return { niveau: 'note', nom, texte: t('clist.top.noFailure') };
    }
    if (past) return { niveau: 'mute', nom: t('csheet.top.unknown'), texte: '' };
    if (read !== undefined) return { niveau: 'note', nom: t('csheet.top.lastRead', { time: when(read, now) }), texte: t('csheet.top.lastReadRunning') };
    if (late) return lateSaid(late);
    // Late or not is not known of every sink: no green.
    if (totals.lag_unread) return { niveau: 'mute', nom: tn('clist.top.running', running), texte: tn('clist.top.unknownSinks', totals.lag_unread) };
    return { niveau: 'ok', nom: tn('clist.top.running', running), texte: t('clist.top.noFailure') };
  };

  const lost = totals.tasks_unassigned ?? 0, again = totals.tasks_restarting ?? 0;
  const up = (paused: string) => [paused, lost ? tn('clist.top.lost', lost) : '', again ? tn('clist.top.again', again) : ''].filter(Boolean).join(', ');
  const upLong = up(totals.paused ? tn('clist.top.upPaused', totals.paused) : t('clist.top.up'));
  const tasks = tile(
    'tasks',
    tn('clist.top.tasks', totals.tasks_running, { total: count(totals.tasks) }),
    narrow && totals.paused ? up(tn('clist.top.upPaused.short', totals.paused)) : upLong,
    { ...(lost || again ? { niveau: 'warn' as const } : {}), ...(narrow && totals.paused ? { bulle: upLong } : {}) },
  );

  const lag = (): TopItem => {
    const { lag, worst, lag_unread } = totals;
    if (lag === undefined) return tile('lag', null, t('clist.top.unreadName'), {}, t(lag_unread ? 'clist.top.lagUnread' : 'clist.top.noSink'));
    const most = lag >= BIG && worst ? t('clist.top.mostFor', { v: kilo(worst.lag), name: worst.name }) : t('clist.top.bySinks');
    // The worst age of the sinks judges, not the number; an age not known leaves it plain.
    const tone = ageTone(totals.behind_ms ?? worst?.behind_ms);
    const long = lag_unread ? `${most} · ${tn('clist.top.unknownSinks', lag_unread)}` : most;
    // Short of room, that the sum is partial is kept, the largest sink goes to the bubble.
    const short = narrow && !!lag_unread;
    return tile('lag', t('clist.top.unread', { v: lag >= BIG ? kilo(lag) : count(lag) }), short ? tn('clist.top.unknownSinks', lag_unread!) : long, { ...(tone === 'warn' || tone === 'bad' ? { niveau: tone } : {}), ...(short ? { bulle: long } : {}) });
  };

  const workers = (): TopItem => {
    if (reading) return tile('workers', null, t('clist.top.workersName'), {}, t('clist.top.reading'));
    const [one] = clusters;
    const libelle = clusters.length === 1 && one
      // Without a version the place of the number closes up.
      ? t(one.reachable ? 'clist.top.answers' : 'clist.top.silent', { version: one.version ?? '' }).replace(' ,', ',')
      : mute.length ? tn('clist.top.someSilent', mute.length, { total: count(clusters.length) }) : t('clist.top.allAnswer', { n: count(clusters.length) });
    const why = mute.map((c) => t('clist.top.why', { name: c.name, why: t(`connect.reason.${c.reason ?? 'unreachable'}`) })).join('\n');
    // No worker counted while a Connect is silent: not known, not none.
    const known = totals.workers > 0 || !mute.length;
    return tile('workers', known ? tn('clist.top.workers', totals.workers) : null, libelle, mute.length ? { niveau: 'bad', bulle: why } : {}, why);
  };

  const said = verdict();
  const niveau = said.niveau === 'note' ? 'mute' : said.niveau;
  const texte = failed ? tn('connect.etat.failed', failed) : mute.length ? tn('connect.etat.down', mute.length) : said.nom;
  return {
    verdict: said,
    pill: { niveau, texte },
    calm: said.niveau === 'ok' || said.niveau === 'note' || !totals.connectors,
    items: [tasks, lag(), workers()],
    axes: {
      connector: t('clist.top.of', { n: count(failed), total: count(totals.connectors) }),
      worker: t('clist.top.of', { n: count(totals.workers_failed), total: count(totals.workers) }),
    },
  };
}
