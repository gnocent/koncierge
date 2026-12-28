<script lang="ts">
  import { router } from '../../lib/router.svelte';
  // The family chosen on the map, in the right column: its figures, its first four consumer groups and the box of its links.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { bytes, written } from '../../lib/format';
  import { count, DASH, per, span } from '../../lib/groupSay';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import { topicsAll } from '../../lib/technical';
  import { session } from '../../lib/session.svelte';
  import { familyCatch } from './catch';
  import { andBytes, meanOf } from '../../lib/volume';
  import { DAY, inSaid, liveOf, readMeanOf, readsIn, relOf, says, signed, type SaidFamily } from './says';
  import { readOf } from './top';

  let { family: f, cluster, base, keep, at }: { family: SaidFamily; cluster: string; base: string; at: number | undefined; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const rows = $derived.by(() => {
    const read = readOf(f);
    const reads = readsIn(f);
    const rel = relOf(f);
    const topics = topicsAll(f.topics, f.technical, tnk, count);
    const msg = (v: number) => t('fboard.top.rate', { v: per(v) });
    return [
      { label: t('fboard.detail.team'), value: f.team ?? t('fboard.detail.noTeam') },
      { label: t('fboard.detail.topics'), value: count(topics.n), ...(topics.tip ? { title: topics.tip } : {}) },
      { label: t('fboard.detail.partitions'), value: count(f.partitions) },
      { label: t('fboard.detail.size'), value: f.past ? DASH : bytes(f.bytes) },
      { label: t('fboard.detail.grown', { d: f.over ?? DAY }), value: f.grown === undefined ? DASH : signed(f.grown, bytes) + (rel !== undefined && Math.abs(rel) >= 0.001 ? `, ${rel > 0 ? '+' : '−'}${written(Math.abs(rel) * 100, Math.abs(rel) >= 0.1 ? 0 : 1)} %` : '') },
      { label: t('fboard.detail.in'), value: andBytes(inSaid(f, { t: tk, tn: tnk }), f.rate, meanOf(f)), whole: true },
      { label: t('fboard.detail.out'), whole: true, value: !liveOf(f).length ? t('fboard.lane.nothing') : read.v === null ? t('fboard.says.unmeasured') : andBytes(read.floor ? t('fboard.top.atLeast', { v: msg(read.v) }) : msg(read.v), read.v, readMeanOf(f)) },
      ...(f.offline ? [{ label: t('fboard.detail.offline'), value: count(f.offline), tone: 'bad' as const }] : []),
      ...(f.under_replicated ? [{ label: t('fboard.detail.under'), value: count(f.under_replicated), tone: 'bad' as const }] : []),
      ...(f.trouble ? [{ label: t(`fboard.detail.reads.${reads}`), value: t('fboard.detail.ofPairs', { n: count(f.trouble), total: count(f.pairs ?? 0) }), tone: reads === 'watched' ? ('warn' as const) : ('bad' as const), whole: true }] : []),
      ...(f.states?.abandoned ? [{ label: t('fboard.detail.abandoned'), value: tn('fboard.top.topics', f.states.abandoned, { n: count(f.states.abandoned) }), tone: 'bad' as const }] : []),
      ...(f.lag ? [{ label: t('fboard.detail.unread'), value: count(f.lag) }] : []),
      ...(familyCatch(f) ? [{ label: t('fboard.detail.catchup'), value: familyCatch(f), whole: true }] : []),
      ...(f.groups ? [{ label: t('fboard.detail.groups'), value: count(f.groups) }] : []),
      ...(f.readers ?? []).slice(0, 4).map((r) => ({
        label: r.group.replace(/-consumer$/, ''),
        whole: !r.stopped && r.age_s === undefined,
        value: r.stopped ? t('fboard.detail.stopped') : r.age_s === undefined ? t('fboard.says.unmeasured') : r.age_s >= 60 ? span(r.age_s) : t('fboard.says.onTime'),
        tone: r.stopped || (r.age_s ?? 0) >= 300 ? ('bad' as const) : r.age_s !== undefined && r.age_s < 60 ? ('ok' as const) : undefined,
      })),
    ];
  });
  // The list of the topics opens in the view and on the axis of this one, on the lag for a family that is late.
  const kept = (path: string, extra?: Record<string, string | undefined>) =>
    keep(path, extra?.tab === 'topics' ? { ...extra, as: router.query.get('as') ?? undefined, by: says(f, 'lag', { t: tk, tn: tnk }).tone === 'bad' ? 'lag' : (router.query.get('by') ?? undefined) } : extra);
  // A team holds topics: an administrator gives them one, and about what happens now.
  const actions = $derived(
    !f.teams && at === undefined && session.info?.super ? [{ text: t('fboard.detail.giveTeam'), onclick: () => router.go(keep(`${base}/org`, { tab: 'teams', as: 'objects', type: 'topic' })), testid: 'family-detail-team' }] : [],
  );
</script>

<ObjectDetail icon="folder" title={f.name} {rows} links={[]} {actions}>
  {#snippet around()}
    <Around {cluster} target={{ kind: 'family', name: f.name }} keep={kept} {at} testids={{ listTestid: 'family-detail-topics', flowTestid: 'family-detail-flows' }} />
  {/snippet}
</ObjectDetail>
