// The verdict, the figures and the pill of the fleet, over the clusters shown and by the level the server gives each. Pure: the words
// are given. Rates and disks are those of the clusters read: the last figures of a lost one are never added as if they were current.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { FleetItem, FleetLine, FleetTopology } from '../../lib/api/home';
import { bytes } from '../../lib/format.ts';
import { count, DASH, part, per } from '../../lib/groupSay.ts';
import { clusterLevel } from '../../lib/level.ts';
import { sayAt, type Words } from './says.ts';

export interface Head {
  verdict: Verdict;
  items: Indicateur[];
  /** The same in fewer words, for a line too narrow to hold them whole. */
  short: { verdict: Verdict; items: Indicateur[] };
  /** The pill of the title; null when nothing can be said of the clusters yet. */
  etat: { niveau: 'ok' | 'warn' | 'bad'; texte: string } | null;
}

/** A cluster that no reading reaches comes first, whatever its level: the server ranks one never joined among those to watch. */
export const lostFirst = (clusters: FleetItem[]): FleetItem[] => {
  const lost = (c: FleetItem) => c.state === 'never' || c.state === 'unreachable' || c.state === 'failed';
  return [...clusters.filter(lost), ...clusters.filter((c) => !lost(c))];
};

export function topline(
  clusters: FleetItem[],
  topology: (id: string) => FleetTopology | undefined,
  w: Pick<Words, 't' | 'tn'>,
  lines?: (id: string) => FleetLine[] | undefined,
): Head {
  const { t, tn } = w;
  const n = clusters.length;
  // A state kept while the reading fails says nothing of now: one that was well is not counted as read.
  const level = (c: FleetItem) => {
    const { niveau } = clusterLevel(c);
    return niveau === 'ok' && c.failing_since ? 'mute' : niveau;
  };
  const at = (niveau: string) => clusters.filter((c) => level(c) === niveau);
  const bad = at('bad'), warn = at('warn'), ok = at('ok'), mute = n - bad.length - warn.length - ok.length;
  const failing = at('mute').filter((c) => c.failing_since).length;
  const fails = failing ? tn('park.top.failing', failing, { n: count(failing) }) : '';
  const lost = bad.filter((c) => c.state === 'unreachable');
  const read = clusters.filter((c) => c.state === 'ok' && !c.failing_since);
  const unjoined = warn.filter((c) => c.state === 'never');
  const never = unjoined[0];

  let verdict: Verdict;
  if (bad.length === 1) {
    const c = bad[0];
    // The lines hold the severe deadlines too, which the counts of the problems leave out.
    const severe = lines?.(c.id)?.filter((l) => l.severity === 'severe').length || c.counts.severe;
    const texte =
      c.state === 'unreachable' ? (c.last_contact === undefined ? t('park.top.lost') : t('park.top.since', { time: sayAt(c.last_contact) }))
      : c.state === 'failed' ? t('park.top.failed')
      : n > 1 ? t('park.top.only', { n: count(n) })
      : severe ? tn('park.top.points', severe, { n: count(severe) }) : t('park.top.act');
    verdict = { niveau: 'bad', nom: c.name, texte };
  } else if (bad.length) {
    verdict = { niveau: 'bad', nom: tn('park.top.badN', bad.length, { n: count(bad.length), of: count(n) }), texte: lost.length ? tn('park.top.lostN', lost.length, { n: count(lost.length) }) : t('park.top.now') };
  } else if (never) {
    const others = warn.length - 1;
    verdict = { niveau: 'warn', nom: never.name, texte: others ? tn('park.top.neverAnd', others, { n: count(others) }) : t('park.top.never') };
  } else if (warn.length) {
    verdict = { niveau: 'warn', nom: tn('park.top.watch', warn.length, { n: count(warn.length) }), texte: t('park.top.calm') };
  } else if (mute) {
    const first = mute - failing ? tn('park.top.reading', mute - failing, { n: count(mute - failing) }) : '';
    verdict = ok.length
      ? { niveau: 'mute', nom: tn('park.top.someWell', ok.length, { n: count(ok.length) }), texte: [fails, first].filter(Boolean).join(' ; ') }
      : { niveau: 'mute', nom: fails || t('park.point.reading'), texte: '' };
  } else {
    verdict = { niveau: 'ok', nom: tn('park.top.all', n, { n: count(n) }), texte: t('park.top.noPoint') };
  }

  if (fails && (bad.length || warn.length)) verdict = { ...verdict, texte: `${verdict.texte} ; ${fails}` };

  // One never joined stays named behind those to act on.
  if (bad.length && never) {
    const also = unjoined.length > 1 ? tn('park.top.neverN', unjoined.length, { n: count(unjoined.length) }) : t('park.top.neverName', { name: never.name });
    verdict = { ...verdict, texte: `${verdict.texte} ; ${also}` };
  }

  const etat = bad.length ? { niveau: 'bad' as const, texte: t('park.etat.act', { n: count(bad.length) }) }
    : warn.length ? { niveau: 'warn' as const, texte: t('park.etat.watch', { n: count(warn.length) }) }
    : n && !mute ? { niveau: 'ok' as const, texte: t('park.etat.ok') }
    : null;

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<Indicateur> = {}): Indicateur => ({
    id, testid: `summary-${id}`, libelle, valeur: valeur ?? DASH, ...more,
    ...(valeur === null ? { indisponible: true, bulle: more.bulle ?? t('park.top.unmeasured'), niveau: undefined } : {}),
  });
  const atLeast = (missing: number, value: string) => (missing ? `≥ ${value}` : value);
  const without = (missing: number) => (missing ? { bulle: tn('park.top.partial', missing, { n: count(missing) }) } : {});
  // The sum of what is measured; the clusters that lack the figure are said.
  const total = (id: string, label: string, figure: (c: FleetItem) => number | undefined) => {
    const known = read.map(figure).filter((v): v is number => v !== undefined);
    return tile(id, known.length ? atLeast(clusters.length - known.length, t('park.top.rate', { v: per(known.reduce((a, b) => a + b, 0)) })) : null, label, known.length ? without(clusters.length - known.length) : {});
  };

  const disks = read.flatMap((c) => (c.summary.storage?.total ? [c.summary.storage] : []));
  const used = disks.reduce((s, d) => s + d.used, 0), room = disks.reduce((s, d) => s + d.total, 0);
  const unsized = clusters.length - disks.length;

  // A cluster read whose brokers have not arrived yet: the count would be short.
  const waiting = read.some((c) => !topology(c.id));
  const uncounted = clusters.filter((c) => !topology(c.id)).length;
  let brokers = 0, down = 0;
  for (const c of clusters) {
    for (const b of topology(c.id)?.racks.flatMap((r) => r.hosts.flatMap((h) => h.brokers)) ?? []) {
      brokers++;
      if (c.state === 'ok' && !b.online) down++;
    }
  }

  const items = [
    ...(bad.length && warn.length ? [tile('watch', tn('park.top.clusters', warn.length, { n: count(warn.length) }), t('park.top.watched'), { niveau: 'warn' })] : []),
    total('produced', t('park.top.produced'), (c) => c.summary.produce),
    total('read', t('park.top.read'), (c) => c.summary.read),
    room
      ? tile('disks', part(used, room), t('park.top.disks', { used: atLeast(unsized, bytes(used)), total: bytes(room) }), without(unsized))
      : tile('disks', null, t('park.top.disksUnknown')),
    brokers && !waiting
      ? tile('brokers', atLeast(uncounted, tn('park.top.brokers', brokers, { n: count(brokers) })),
          down ? tn('park.top.down', down, { n: count(down) }) : t(read.length < clusters.length ? 'park.top.lastContact' : 'park.top.running'),
          { ...(down ? { niveau: 'bad' as const } : {}), ...without(uncounted) })
      : tile('brokers', null, t('park.top.brokersUnknown')),
  ];
  const words = (it: Indicateur): Partial<Indicateur> => {
    if (it.indisponible) return {};
    if (it.id === 'watch') return { valeur: count(warn.length), libelle: t('park.top.watched') };
    if (it.id === 'produced' || it.id === 'read') return { valeur: it.valeur.replace(/ [^ ]*\/s$/, ''), libelle: t(`park.top.short.${it.id}`) };
    if (it.id === 'disks') return { libelle: t('park.top.short.disks'), bulle: it.bulle ?? it.libelle };
    return { valeur: atLeast(uncounted, count(brokers)), libelle: down ? tn('park.top.short.down', down, { n: count(down) }) : t('park.top.short.brokers') };
  };
  const short = {
    verdict: bad.length > 1 ? { ...verdict, nom: t('park.top.short.bad', { n: count(bad.length), of: count(n) }) } : verdict,
    items: items.map((it) => ({ ...it, ...words(it) })),
  };
  return { verdict, items, short, etat };
}
