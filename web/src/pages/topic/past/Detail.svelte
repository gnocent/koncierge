<script lang="ts">
  // The right column of the History tab: what is chosen says. A change, a partition, a hole of the collection, else the messages by day.
  import { copies } from '../../../lib/copies.ts';
  import JustBefore from '../../../components/JustBefore.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api, type CurvePoint, type DashboardBlock, type TopicDetail, type TopicProfile } from '../../../lib/api';
  import { bytes, duration, shortDate, timeOfDay } from '../../../lib/format';
  import { count, DASH, hour, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { prefs } from '../../../lib/prefs.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { alertStart } from '../../../lib/ruleLines';
  import { session } from '../../../lib/session.svelte';
  import type { Way } from '../../../lib/ways';
  import type { TabProps } from '../tabs';
  import type { Pick as Chosen } from './advice';
  import PartCurves from './PartCurves.svelte';
  import { effectOf } from './effect';
  import { type Change, type LeadersMoved, type PastFacts } from './facts';
  import { changeSay, settingName, valueSay } from './top';

  let { pick, f, old = false, points, topic, cluster, name, base, keep, at, win, before, shut, propose }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at' | 'win' | 'topic' | 'shut' | 'propose'> & {
    pick: Chosen;
    f: PastFacts;
    /** The last reading failed: no gesture is offered on it. */
    old?: boolean;
    points: CurvePoint[];
    before: number | undefined;
  } = $props();

  type Row = { label: string; value: string | number; tone?: 'ok' | 'warn' | 'bad'; testid?: string };
  const words = { t, tn };
  const time = (s: number) => hour(s);
  const day = (s: number) => `${shortDate(s * 1000)} ${timeOfDay(s * 1000)}`;
  const page = (extra: Record<string, string | undefined>) => keep(`${base}/t/${enc(name)}`, extra);

  /** « Alert here », as a curve writes it. */
  function alert(kind: 'topic_end' | 'topic_bytes' | 'end', key: string): Way[] {
    const start = at === undefined && session.info?.super ? alertStart(kind, key, name) : null;
    return start ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: start.metric, scope: start.scope, object: start.object }) }] : [];
  }

  const change = $derived.by((): { icon: 'configuration' | 'crown' | 'copies'; title: string; rows: Row[]; links: Way[]; actions?: { text: string; onclick: () => void; testid: string }[] } | null => {
    if (pick.kind !== 'change') return null;
    const c = pick.change;
    const by: Row[] = 'by' in c && c.by ? [{ label: t('tpast.d.by'), value: c.by }] : [];
    if (c.kind === 'config') {
      const e = effectOf(c, points, f.changes);
      return {
        icon: 'configuration', title: settingName(c.setting, words),
        rows: [
          { label: t('tpast.d.setting'), value: c.setting },
          { label: t('tpast.d.before'), value: valueSay(c.setting, c.from, words) },
          { label: t('tpast.d.after'), value: valueSay(c.setting, c.to, words) },
          { label: t('tpast.d.changed'), value: day(c.at) },
          ...by,
          ...(e ? [{ label: t('tpast.d.effect'), value: `−${bytes(e.bytes)}` }, { label: t('tpast.d.in'), value: span(e.after) }] : []),
        ],
        actions: shut === null && at === undefined && !old ? [{ text: t('tpast.d.revert', { v: valueSay(c.setting, c.from, words) }), onclick: () => propose({ [c.setting]: c.from === '' ? null : c.from }), testid: 'topic-past-revert' }] : [],
        links: [{ href: page({ tab: 'config', lu: `setting:${c.setting}` }) }, ...alert(c.setting.startsWith('retention.') ? 'topic_bytes' : 'topic_end', name)],
      };
    }
    if (c.kind === 'leaders') {
      return {
        icon: 'crown', title: t('tpast.d.leaders'),
        rows: [
          { label: t('tpast.row.left'), value: count(c.moved.length) },
          { label: t('tpast.d.shrunk'), value: count(c.shrunk.length) },
          ...(c.fewest ? [{ label: t('tpast.d.copies'), value: t('tpast.d.copiesOf', { n: c.fewest.isr, of: c.fewest.of }) }] : []),
          ...(c.fewest && topic.summary.min_isr !== undefined ? [{ label: t('tpast.d.minIsr'), value: count(topic.summary.min_isr) }] : []),
          { label: t('tpast.d.from'), value: day(c.since) },
          { label: t('tpast.d.to'), value: c.until === null ? t('tpast.d.going') : day(c.until), tone: c.until === null ? 'bad' : undefined },
        ],
        links: c.broker === null ? [] : [{ href: keep(`${base}/b/${c.broker}`) }],
        actions: [{ text: t('tpast.d.touched'), onclick: () => router.set({ parts: '1' }, false), testid: 'topic-past-touched' }],
      };
    }
    const rows: Row[] =
      c.kind === 'replicas' ? [{ label: t('tpast.d.changed'), value: day(c.at) }, { label: t('tpast.top.partitions'), value: count(c.count) }, { label: t('tpast.d.in'), value: span(c.until - c.at) }]
      : c.kind === 'partitions' ? [{ label: t('tpast.d.changed'), value: day(c.at) }, { label: t('tpast.d.before'), value: count(c.from) }, { label: t('tpast.d.after'), value: count(c.to) }, ...by]
      : [{ label: t('tpast.d.changed'), value: day(c.at) }, { label: t('tpast.top.partitions'), value: count(c.partitions) }, ...by];
    return { icon: 'copies', title: changeSay(c, words), rows, links: [{ href: page({ tab: 'partitions' }) }] };
  });

  const partition = $derived.by(() => {
    if (pick.kind !== 'partition') return null;
    const id = pick.id;
    const p = topic.partitions?.find((q) => q.id === id);
    if (!p) return null;
    const moves: Row[] = f.changes
      .filter((c): c is LeadersMoved => c.kind === 'leaders')
      .flatMap((c) => c.moved.filter((m) => m.id === id).map((m) => ({ label: day(c.at), value: m.to < 0 ? t('tpast.d.offline') : m.from < 0 ? t('tpast.around.broker', { id: m.to }) : t('tpast.d.moved', { from: m.from, to: m.to }), tone: 'bad' as const })));
    const c = copies(p);
    const out = c.of - c.isr;
    const rows: Row[] = [
      { label: t('tpast.d.leader'), value: p.leader < 0 ? t('tpast.d.none') : t('tpast.around.broker', { id: p.leader }) },
      { label: t('tpast.d.replicas'), value: p.replicas.join(', ') },
      { label: t('tpast.row.out'), value: count(out), tone: out ? 'warn' : undefined },
      ...moves,
    ];
    return {
      title: t('tpast.part.name', { p: id }),
      rows,
      links: [
        { href: page({ tab: 'partitions', lu: `partition:${id}` }), more: t('tpast.d.thisPart') },
        { href: page({ tab: 'messages', partition: String(id) }), more: t('tpast.d.messages') },
        ...alert('end', `${name}/${id}`),
      ],
    };
  });

  const pinned = $derived<DashboardBlock>({ id: '', form: 'line', title: '', w: 0, h: 0, clusters: [cluster], object: 'topic', selection: { mode: 'names', names: [name] }, measure: 'topic_rate', reduce: 'each', window: '24h' });

  let profile = $state.raw<TopicProfile | null>(null);
  $effect(() => {
    if (pick.kind !== 'messages') return;
    const to = at ?? Date.now();
    const days = win === '15d' ? 15 : 14;
    const q = { tz: prefs.zone === 'utc' ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC', from: to - days * 86_400_000, to };
    const [c, n] = [cluster, name];
    const ctrl = new AbortController();
    profile = null;
    api.topicProfile(c, n, q, ctrl.signal).then(
      (r) => !ctrl.signal.aborted && (profile = r),
      () => {},
    );
    return () => ctrl.abort();
  });
  const days = $derived(profile?.days.slice(-14) ?? []);
  const most = $derived(Math.max(1, ...days.map((d) => d.messages)));
  // The age of the oldest message kept, from the partition that keeps the least to the one that keeps the most.
  const oldest = $derived.by(() => {
    const ages = (topic.retention?.partitions ?? []).flatMap((p) => (p.age_min_ms === undefined || p.age_max_ms === undefined ? [] : [[p.age_min_ms, p.age_max_ms]]));
    if (!ages.length) return DASH;
    const [lo, hi] = [Math.min(...ages.map((a) => a[0])), Math.max(...ages.map((a) => a[1]))];
    const days = (ms: number) => Math.round(ms / 86_400_000);
    return hi < 2 * 86_400_000 || days(lo) === days(hi) ? duration(hi) : t('tpast.d.ageDays', { lo: days(lo), hi: days(hi) });
  });
  const unmeasured = $derived(t('tpast.top.notMeasured'));
  // The retention in force: the summary of one topic does not carry it, its effective retention does.
  const kept = $derived(topic.summary.retention_set_ms ?? topic.retention?.set_ms);
  const rows = $derived<Row[]>([
    { label: t('tpast.d.median'), value: profile?.median === undefined ? unmeasured : count(profile.median) },
    // The busiest hour is only served while two whole days are not known: the busiest day then.
    profile?.peak ? { label: t('tpast.d.peakDay'), value: count(profile.peak.messages) } : { label: t('tpast.d.peakHour'), value: profile?.peak_hour ? count(profile.peak_hour.messages) : unmeasured },
    { label: t('tpast.d.meanSize'), value: f.meanSize === undefined ? unmeasured : bytes(f.meanSize) },
    { label: t('tpast.d.oldest'), value: oldest },
    { label: t('tpast.d.retention'), value: kept === undefined ? unmeasured : kept < 0 ? t('tpast.noLimit') : span(kept / 1000) },
  ]);
</script>

<div class="column" data-testid="topic-past-detail">
  {#if change}
    <ObjectDetail icon={change.icon} title={change.title} rows={change.rows} links={change.links} actions={change.actions} />
  {:else if partition}
    <ObjectDetail icon="crown" title={partition.title} rows={partition.rows} links={partition.links}
      actions={[{ text: t('tpast.d.chrono'), onclick: () => router.set({ lu: `partition:${pick.kind === 'partition' ? pick.id : ''}`, form: 'chrono' }, false), testid: 'topic-past-chrono' }]}>
      {#snippet below()}{#if pick.kind === 'partition'}<PartCurves {cluster} topic={name} id={pick.id} {at} {win} />{/if}{/snippet}
    </ObjectDetail>
  {:else if pick.kind === 'hole' && f.holes.length}
    {@const h = f.holes[0]}
    <ObjectDetail icon="stopwatch" title={t('tpast.d.collect')} links={[]} rows={[
      { label: t('tpast.d.stopped'), value: time(h.from), tone: 'warn' },
      { label: t('tpast.d.resumed'), value: h.open ? t('tpast.d.notYet') : time(h.to) },
      { label: t('tpast.d.during'), value: span(h.to - h.from) },
    ]} />
  {:else}
    <ObjectDetail icon="messages" title={t('tpast.d.perDay')} {rows} links={alert('topic_end', name)} pin={at === undefined ? { block: pinned, testid: 'topic-past-pin' } : undefined}>
      {#if days.length}
        <svg class="days" viewBox="0 0 227 62" width="100%" role="img" aria-label={t('tpast.d.perDay')}>
          {#each days as d, i (d.day)}
            {@const w = 227 / days.length}
            {@const h = (d.messages / most) * 58}
            <rect class:part={!d.complete} x={i * w + 1.5} y={62 - h} width={Math.max(1, w - 3)} height={h} rx="2"><title>{d.day} · {count(d.messages)}</title></rect>
          {/each}
          {#if profile?.median !== undefined}<line x1="0" x2="227" y1={62 - (profile.median / most) * 58} y2={62 - (profile.median / most) * 58} />{/if}
        </svg>
        <p class="ends"><span>{shortDate(Date.parse(days[0].day))}</span><span>{shortDate(Date.parse(days.at(-1)!.day))}</span></p>
      {/if}
    </ObjectDetail>
  {/if}
  {#if before}
    <JustBefore {cluster} kind="topic" {name} {before} />
  {/if}
</div>

<style>
  .column {
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .ends {
    display: flex;
    justify-content: space-between;
    margin: 0;
    color: var(--muted);
    font-size: var(--t1);
  }
  .days rect {
    fill: color-mix(in srgb, var(--accent) 35%, transparent);
    stroke: var(--accent);
  }
  .days rect.part {
    fill: none;
    stroke-dasharray: 3 2;
  }
  .days line {
    stroke: var(--text);
  }
</style>
