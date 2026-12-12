<script lang="ts">
  // The inside of a broker (v31, lot A2): what it holds and what it receives, topic by topic, as shares of its disk, of what its disk
  // gained since yesterday, or of what it is written. The measure "Rôle" is the picture of the replicas as it has always been.
  // Every figure is read from what the collection kept: a size deduced from the size of the partitions is said "≈".
  import { untrack } from 'svelte';
  import { api, type BrokerInside, type BrokerWrite, type InsideRow, type LogDir, type Replica, type WriteRow } from '../lib/api';
  import { dirLed } from '../lib/dirsChange';
  import { bytes, dateTime, duration, num, pct, rate } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import { bytesPerSecond } from '../lib/volume';
  import Blocks, { type Choice } from './Blocks.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Info from './Info.svelte';
  import ReplicaCanvas from './ReplicaCanvas.svelte';

  let {
    cluster,
    id,
    at,
    replicas,
    moving,
    logDirs,
    onopen,
    onpick,
  }: {
    cluster: string;
    id: number;
    at: number | undefined;
    /** The replicas of the broker, as the page read them: the picture of the measure "Rôle". */
    replicas: Replica[];
    moving: number;
    /** The directories of the broker as the page read them: they carry `led`, the whole count the topics of the inside (cut at 20) cannot give. */
    logDirs?: LogDir[] | null;
    onopen: (r: Replica) => void;
    /** A topic chosen on its bar: the page opens its detail. */
    onpick?: (topic: string) => void;
  } = $props();

  type Measure = 'role' | 'disk' | 'growth' | 'msgs' | 'bytes';
  const MEASURES: Measure[] = ['role', 'disk', 'growth', 'msgs', 'bytes'];
  const measureText: Record<Measure, Key> = {
    role: 'inside.m.role',
    disk: 'inside.m.disk',
    growth: 'inside.m.growth',
    msgs: 'inside.m.msgs',
    bytes: 'inside.m.bytes',
  };

  let measure = $state<Measure>('role');
  /** A log directory of the broker kept (`?dir=`): the replicas it holds only, roles and disk, in the last reading. */
  const dir = $derived(at === undefined ? router.query.get('dir') : null);
  const leaf = (p: string) => p.replace(/\/+$/, '').split('/').pop() || p;
  let lastDir: string | null = null;
  $effect(() => {
    if (dir && measure !== 'role' && measure !== 'disk') measure = 'disk';
  });
  /** The topic unfolded into its partitions. */
  let opened = $state<string | null>(null);

  const poll = new Poll();
  let disk = $state.raw<BrokerInside | null>(null);
  let growth = $state.raw<BrokerInside | null>(null);
  let write = $state.raw<BrokerWrite | null>(null);

  $effect(() => {
    const [c, b, d, m, topic, dr] = [cluster, id, at, measure, opened, dir];
    untrack(() => {
      if (dr !== lastDir) {
        lastDir = dr;
        disk = null;
        growth = null;
      }
      if (m === 'role' && !dr) {
        poll.stop();
        return;
      }
      poll.start(async (signal) => {
        if (m === 'msgs' || m === 'bytes') {
          const r = await api.brokerInside(c, b, { measure: m, topic: topic ?? undefined, at: d }, signal);
          if (!signal.aborted) write = r;
          return;
        }
        // The disk is read with what it gained since yesterday, side by side: two readings of the same collection.
        const mm = m === 'role' ? 'disk' : m;
        const [r, g] = await Promise.all([
          api.brokerInside(c, b, { measure: mm, topic: topic ?? undefined, at: d, dir: dr ?? undefined }, signal),
          mm === 'disk' && !dr ? api.brokerInside(c, b, { measure: 'growth', at: d }, signal).catch(() => null) : Promise.resolve(null),
        ]);
        if (signal.aborted) return;
        if (mm === 'disk') {
          disk = r;
          growth = g;
        } else growth = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const byFamily = $derived(replicas.length > 2000);
  const writing = $derived(measure === 'msgs' || measure === 'bytes');
  const data = $derived<BrokerInside | null>(measure === 'disk' ? disk : measure === 'growth' ? growth : null);
  const written = $derived(writing && write?.measure === measure ? write : null);
  const answered = $derived((measure === 'role' && !dir) || (measure === 'role' ? !!disk : !!data) || !!written);
  const led = $derived(dir ? dirLed(logDirs, dir) : null);

  /** One line of the ranking: a topic, or a partition under it. `share` and `share2` are percentages, 0 to 100, as the server sends them. */
  interface Line {
    key: string;
    topic: string;
    /** A partition: its number. */
    part?: number;
    name: string;
    share: number;
    main: string;
    /** The second column: the share of the growth of the day (measure disk), or nothing. */
    share2?: number;
    text2?: string;
    note?: string;
    tip: string;
    kids?: Line[];
  }

  const retention = (ms: number | undefined) =>
    ms === undefined ? '' : ms < 0 ? t('inside.retention.none') : t('inside.retention', { d: ms % 86_400_000 === 0 ? `${ms / 86_400_000} ${t('inside.day')}` : duration(ms) });
  const nameTip = (topic: string, ms: number | undefined, extra = '') => [topic, retention(ms), extra].filter(Boolean).join('\n');
  const approx = (s: string, est: boolean | undefined) => (est ? `≈ ${s}` : s);
  const signed = (n: number) => `${n < 0 ? '−' : '+'}${bytes(Math.abs(n))}`;
  const partName = (p: number, role?: string) => (role ? t('inside.part', { p, role: t(`replica.role.${role}` as Key) }) : t('inside.partOnly', { p }));

  function partitionsOf(topic: string, rows: InsideRow[], total: number, grown: number, kind: 'disk' | 'growth'): Line[] {
    return rows
      .filter((r) => r.topic === topic)
      .map((r) => {
        const value = kind === 'disk' ? r.bytes : r.bytes - r.bytes_before;
        const known = r.known && (kind === 'disk' || r.known_before);
        const base = kind === 'disk' ? total : grown;
        return {
          key: `${topic}/${r.partition}`,
          topic,
          part: r.partition,
          name: partName(r.partition, r.role),
          share: known && base > 0 ? (Math.max(0, value) / base) * 100 : 0,
          main: known ? approx(kind === 'disk' ? bytes(r.bytes) : signed(value), r.estimated) : '—',
          tip: known ? '' : t('inside.sizeUnknown'),
        };
      });
  }

  function writeParts(topic: string, rows: WriteRow[]): Line[] {
    return rows
      .filter((r) => r.topic === topic)
      .map((r) => ({
        key: `${topic}/${r.partition}`,
        topic,
        part: r.partition,
        name: t('inside.partOnly', { p: r.partition }),
        share: r.share,
        main: r.known ? (measure === 'bytes' ? `≈ ${bytesPerSecond(r.rate)}` : t('inside.perSecond', { n: rate(r.rate) })) : '—',
        tip: r.known ? '' : t('inside.rateUnknown'),
      }));
  }

  const lines = $derived.by<Line[]>(() => {
    if (data && measure === 'disk') {
      const gain = new Map((growth?.topics ?? []).map((x) => [x.topic, x]));
      return data.topics.map((x) => {
        const g = gain.get(x.topic);
        return {
          key: x.topic,
          topic: x.topic,
          name: x.topic,
          share: x.share,
          main: x.unknown && !x.bytes ? '—' : approx(bytes(x.bytes), x.estimated),
          share2: g?.growth_share,
          text2: g?.growth !== undefined ? `≈ ${signed(g.growth)}` : undefined,
          note: x.unknown ? t('inside.unknownSome', { n: num(x.unknown) }) : undefined,
          tip: nameTip(x.topic, x.retention_ms),
          kids: opened === x.topic ? partitionsOf(x.topic, data.partitions ?? [], data.total, 0, 'disk') : undefined,
        };
      });
    }
    if (data && measure === 'growth') {
      return data.topics.map((x) => ({
        key: x.topic,
        topic: x.topic,
        name: x.topic,
        share: x.growth_share ?? 0,
        main: x.growth !== undefined ? approx(signed(x.growth), true) : '—',
        tip: nameTip(x.topic, x.retention_ms),
        kids: opened === x.topic ? partitionsOf(x.topic, data.partitions ?? [], data.total, data.grown ?? 0, 'growth') : undefined,
      }));
    }
    if (written) {
      return written.topics.map((x) => ({
        key: x.topic,
        topic: x.topic,
        name: x.topic,
        share: x.share,
        main: x.unknown && !x.rate ? '—' : measure === 'bytes' ? `≈ ${bytesPerSecond(x.rate)}` : t('inside.perSecond', { n: rate(x.rate) }),
        note: x.unknown ? (measure === 'bytes' ? t('inside.compactedSome', { n: num(x.unknown) }) : t('inside.unknownSome', { n: num(x.unknown) })) : undefined,
        tip: nameTip(x.topic, x.retention_ms),
        kids: opened === x.topic ? writeParts(x.topic, written.partitions ?? []) : undefined,
      }));
    }
    return [];
  });

  // The topics that gave back room (measure growth), apart: the shares of the growth are those of what grew.
  const shrinking = $derived(measure === 'growth' && data ? (data.shrinking ?? []) : []);
  const others = $derived(data?.others ?? written?.others);
  const gains = $derived(measure === 'disk' && !!growth && !growth.then_missing && !growth.sizes_unknown);

  // The sentence over the ranking.
  const summary = $derived.by(() => {
    if (written) {
      // Nothing kept for the date: no figure to sum up, the sentence of the lack says it.
      if (written.traffic === 'not_kept') return '';
      const bytesText = measure === 'bytes' ? ` ≈ ${bytesPerSecond(written.total)}` : '';
      return t(measure === 'bytes' ? 'inside.sumBytes' : 'inside.sumMsgs', { n: bytesText || rate(written.total), led: num(written.led) });
    }
    if (!data) return '';
    if (measure === 'disk') {
      const base = t('inside.sumDisk', { size: approx(bytes(data.total), data.estimated), n: num(data.topics.length + (data.others?.count ?? 0)), replicas: num(data.replicas) });
      return gains && growth?.then ? `${base} · ${t('inside.sumGain', { v: `≈ ${signed((growth.grown ?? 0) - (growth.shrunk ?? 0))}`, since: dateTime(growth.then) })}` : base;
    }
    // No capture at the date compared: no growth to sum up (the sentence of the lack says it), not a growth of nothing.
    return data.then && !data.then_missing ? t('inside.sumGrowth', { v: `≈ ${signed((data.grown ?? 0) - (data.shrunk ?? 0))}`, since: dateTime(data.then) }) : '';
  });
  // What the ranking cannot say.
  const lack = $derived.by(() => {
    if (data?.sizes_unknown) return t('inside.sizesUnknown');
    if (measure === 'growth' && data?.then_missing) return t('inside.noCapture', { date: data.oldest_at ? dateTime(data.oldest_at) : '—' });
    if (written?.traffic === 'not_kept') return t('inside.notKept');
    return '';
  });

  // The proportional map, under the ranking: the replicas as the last reading holds them, the side of a tile what the replica is worth
  // (its size, or the messages per second written to the partition it leads), its colour its share of the measure. Live only: the sizes and
  // the rates of the partitions are those of the last reading. The growth has none by partition: it is read in the ranking, topic by topic.
  const focus = $derived(router.query.get('focus'));
  const worth = $derived.by<((r: Replica) => number | undefined) | null>(() => {
    if (at !== undefined || dir) return null;
    if (measure === 'disk') return (r) => (r.size && r.size > 0 ? r.size : undefined);
    if (measure === 'msgs' || measure === 'bytes') return (r) => (r.role === 'leader' && r.rate && r.rate > 0 ? r.rate : undefined);
    return null;
  });
  const drawn = $derived(worth ? replicas.filter((r) => worth(r) !== undefined) : []);
  const mapTotal = $derived(worth ? drawn.reduce((n, r) => n + (worth(r) ?? 0), 0) : 0);
  const shareOf = (r: Replica) => (worth && mapTotal > 0 ? (worth(r) ?? 0) / mapTotal : 0);
  const tone = (r: Replica) => (shareOf(r) >= 0.05 ? '--share-hi' : shareOf(r) >= 0.02 ? '--share-mid' : '--share-lo');
  const describe = (r: Replica) =>
    [
      t('replica.tip', { topic: r.topic, partition: r.partition, role: t(`replica.role.${r.role}` as Key) }),
      measure === 'disk' ? bytes(r.size) : t('inside.perSecond', { n: rate(r.rate) }),
      t('inside.mapShare', { v: pct(shareOf(r) * 100) }),
    ].join(' · ');

  // The topics of the picture of the roles, as bars: what each holds of the replicas of the broker, its leaders drawn apart. The tiles stay below, grouped by topic.
  const BARS = 12;
  const bars = $derived.by(() => {
    const by = new Map<string, { topic: string; n: number; led: number }>();
    for (const r of replicas) {
      const b = by.get(r.topic) ?? { topic: r.topic, n: 0, led: 0 };
      b.n++;
      if (r.role === 'leader') b.led++;
      by.set(r.topic, b);
    }
    return [...by.values()].sort((a, b) => b.n - a.n || a.topic.localeCompare(b.topic));
  });
  const barMax = $derived(bars[0]?.n ?? 1);

  const toggle = (topic: string) => (opened = opened === topic ? null : topic);
  const topicHref = (topic: string) => href(`/c/${enc(cluster)}/t/${enc(topic)}`, { at: router.query.get('at'), win: router.query.get('win'), broker: id });
  const groupsHref = (topic: string) => href(`/c/${enc(cluster)}/t/${enc(topic)}`, { tab: 'consumers', at: router.query.get('at'), win: router.query.get('win'), broker: id });
  const choices = $derived<Choice<Measure>[]>(MEASURES.filter((m) => !dir || m === 'role' || m === 'disk').map((m) => ({ value: m, text: t(measureText[m]) })));
</script>

<section class="panel zone" data-anchor="inside" data-testid="broker-inside" data-measure={measure}>
  <header>
    <h2>{t('inside.title')}</h2>
    <span class="muted small">{measure === 'role' ? (byFamily ? t('broker.byFamily') : t('broker.byTopic')) : t('inside.shares')}</span>
    {#if measure === 'role' && moving}<span class="muted small">{num(moving)} {t('broker.moving')}</span>{/if}
    {#if dir}
      <span class="badge" data-testid="inside-dir" data-dir={dir}>
        {t('inside.dir')} <span class="mono" use:tip={dir}>{leaf(dir)}</span>
        <button type="button" class="x" aria-label={t('inside.dirRemove')} data-testid="inside-dir-clear" onclick={() => router.set({ dir: null })}>×</button>
      </span>
    {/if}
    <Info text={t('inside.help')} />
  </header>
  {#if dir}<p class="muted small" data-testid="inside-dir-note">{t('inside.dirNote')}</p>{/if}
  <Blocks label={t('inside.measure')} {choices} value={measure} onchange={(m) => ((measure = m), (opened = null))} name="inside-measure" />

  {#if measure === 'role' && dir}
    {#if disk}
      <p data-testid="inside-dir-role">{led === null ? tn('inside.dirRole.noled', disk.replicas) : tn('inside.dirRole', disk.replicas, { led: num(led) })}</p>
    {:else if poll.status === 'failed'}
      <p class="failed" data-testid="inside-failed">
        {t('inside.failed', { msg: poll.message })}
        <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
      </p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  {:else if measure === 'role'}
    {#if replicas.length}
      <div class="bars" role="list" aria-label={t('phys.rep.bars.title')} data-testid="inside-bars" data-topics={bars.length}>
        {#each bars.slice(0, BARS) as b (b.topic)}
          <div class="bar-line" role="listitem" data-testid="inside-bar-{b.topic}" use:tip={t('phys.rep.bars.row', { topic: b.topic, n: num(b.n), led: num(b.led) })}>
            <button type="button" class="cut mono pick" onclick={() => onpick?.(b.topic)} data-testid="inside-bar-pick-{b.topic}">{b.topic}</button>
            <span class="track" aria-hidden="true"><i class="all" style:--w={b.n / barMax}><i class="led" style:--w={b.led / b.n}></i></i></span>
            <b>{num(b.n)}</b>
          </div>
        {/each}
        {#if bars.length > BARS}<p class="muted small">{t('phys.rep.bars.others', { n: num(bars.length - BARS) })}</p>{/if}
      </div>
      <ReplicaCanvas items={replicas} {onopen} {focus} />
    {:else}
      <p class="muted" data-testid="inside-empty">{t('inside.empty')}</p>
    {/if}
  {:else if poll.status === 'failed' && !answered}
    <p class="failed" data-testid="inside-failed">
      {t('inside.failed', { msg: poll.message })}
      <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
    </p>
  {:else if !answered}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !replicas.length}
    <p class="muted" data-testid="inside-empty">{t('inside.empty')}</p>
  {:else}
    {#if summary}<p class="summary" data-testid="inside-summary">{summary}</p>{/if}
    {#if lack}<p class="muted lack" data-testid="inside-lack">{lack}</p>{/if}
    {#if lines.length}
      <div class="rank" role="list" data-testid="inside-rank" data-lines={lines.length}>
        <div class="rh" aria-hidden="true">
          <span>{t('inside.col.topic')}</span>
          <span>{measure === 'disk' ? t('inside.col.disk') : measure === 'growth' ? t('inside.col.growth') : t('inside.col.write')}</span>
          {#if gains}<span>{t('inside.col.gain')}</span>{/if}
          <span></span>
        </div>
        {#each lines as l (l.key)}
          {@render row(l, false)}
          {#each l.kids ?? [] as k (k.key)}{@render row(k, true)}{/each}
        {/each}
      </div>
      {#if others && others.count > 0}
        <p class="muted small others" data-testid="inside-others">{t('inside.others', { n: num(others.count), share: pct(measure === 'growth' ? (others.growth_share ?? 0) : others.share) })}</p>
      {/if}
      {#if shrinking.length}
        <div class="shrink" data-testid="inside-shrinking">
          <b>{t('inside.shrinking')}</b>
          <ul>
            {#each shrinking as s (s.topic)}<li><span class="cut" use:tip={nameTip(s.topic, s.retention_ms)}>{s.topic}</span> <span class="mono">≈ {signed(s.growth ?? 0)}</span></li>{/each}
          </ul>
        </div>
      {/if}
    {:else if !lack}
      <p class="muted" data-testid="inside-nothing">{t('inside.nothing')}</p>
    {/if}
    {#if worth && drawn.length}
      <figure class="map" data-testid="inside-map" data-tiles={drawn.length}>
        <figcaption class="muted small">{t(measure === 'disk' ? 'inside.mapDisk' : 'inside.mapWrite')}</figcaption>
        <ReplicaCanvas items={drawn} {onopen} {worth} area {tone} {describe} {focus} />
        <p class="legend muted small">
          <span><i class="sw" style="background: var(--share-hi)"></i>{t('inside.legend.hi')}</span>
          <span><i class="sw" style="background: var(--share-mid)"></i>{t('inside.legend.mid')}</span>
          <span><i class="sw" style="background: var(--share-lo)"></i>{t('inside.legend.lo')}</span>
          {#if replicas.length > drawn.length}<span data-testid="inside-map-undrawn">{t('inside.mapUndrawn', { n: num(replicas.length - drawn.length) })}</span>{/if}
        </p>
      </figure>
    {/if}
  {/if}
</section>

{#snippet row(l: Line, sub: boolean)}
  <div class="line" class:sub role="listitem" data-testid={sub ? `inside-part-${l.key}` : `inside-topic-${l.key}`} data-share={l.share.toFixed(4)}>
    <span class="name">
      {#if !sub}
        <button type="button" class="fold" aria-expanded={opened === l.topic} aria-label={t('inside.unfold', { topic: l.topic })} data-testid={`inside-fold-${l.topic}`} onclick={() => toggle(l.topic)}>{opened === l.topic ? '▾' : '▸'}</button>
      {/if}
      <span class="cut" use:tip={l.tip || l.name}>{l.name}</span>
    </span>
    <span class="share">
      <span class="bar" aria-hidden="true"><i style:--w={Math.min(1, l.share / 100)}></i></span>
      <b>{pct(l.share)}</b>
      <span class="mono">{l.main}</span>
      {#if l.note}<span class="muted small">{l.note}</span>{/if}
    </span>
    {#if gains}
      <span class="share gain">
        {#if l.share2 !== undefined}
          <span class="bar" aria-hidden="true"><i style:--w={Math.min(1, l.share2 / 100)}></i></span>
          <b>{pct(l.share2)}</b>
          <span class="mono">{l.text2 ?? ''}</span>
        {/if}
      </span>
    {/if}
    <span class="go">
      {#if !sub}<a href={topicHref(l.topic)} use:tip={t('inside.openTopic', { topic: l.topic })} aria-label={t('inside.openTopic', { topic: l.topic })} data-testid={`inside-open-${l.topic}`}><CurveIcon name="cylinder" size={14} testid="inside-open-picto" /><span aria-hidden="true">↗</span></a>{/if}
      {#if !sub}<a href={groupsHref(l.topic)} use:tip={t('inside.openGroups', { topic: l.topic })} aria-label={t('inside.openGroups', { topic: l.topic })} data-testid={`inside-groups-${l.topic}`}><CurveIcon name="people" size={14} testid="inside-groups-picto" /><span aria-hidden="true">↗</span></a>{/if}
    </span>
  </div>
{/snippet}

<style>
  .x {
    padding: 0 var(--s1);
    margin-left: var(--s1);
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .summary {
    margin: var(--s2) 0 var(--s1);
    font-weight: 600;
    font-size: var(--t2);
  }
  .lack,
  .others {
    margin: var(--s1) 0;
  }
  .failed {
    color: var(--warn-ink);
  }
  .rank {
    display: grid;
    margin-top: var(--s1);
  }
  .rh,
  .line {
    display: grid;
    grid-template-columns: minmax(8rem, 1.3fr) minmax(12rem, 1.6fr) auto;
    align-items: center;
    gap: var(--s1) var(--s3);
    padding: var(--s1) 0;
  }
  .rank:has(.gain) .rh,
  .rank:has(.gain) .line {
    grid-template-columns: minmax(8rem, 1.3fr) minmax(12rem, 1.6fr) minmax(12rem, 1.4fr) auto;
  }
  .rh {
    font-size: var(--t1);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
  }
  .line {
    font-size: var(--t1);
    border-bottom: 1px solid color-mix(in srgb, var(--border) 50%, transparent);
  }
  .line.sub {
    background: var(--layer);
    font-size: var(--t1);
  }
  .line.sub .name {
    padding-left: var(--s5);
  }
  .name {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .fold {
    flex: none;
    border: none;
    background: none;
    padding: 0 var(--s1);
    color: var(--muted);
    cursor: pointer;
  }
  .share {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .bar {
    position: relative;
    flex: 1 1 4rem;
    max-width: 10rem;
    height: 8px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--disk);
  }
  .gain .bar i {
    background: var(--role-moving);
  }
  .go {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .go a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    text-decoration: none;
  }
  .bars {
    display: grid;
    gap: var(--s1);
    margin: var(--s1) 0 var(--s2);
  }
  .pick {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-size: inherit;
    text-align: left;
    cursor: pointer;
  }
  .pick:hover {
    text-decoration: underline;
  }
  .bar-line {
    display: grid;
    grid-template-columns: minmax(8rem, 1.3fr) minmax(8rem, 3fr) 3rem;
    align-items: center;
    gap: var(--s3);
    font-size: var(--t1);
  }
  .track {
    height: 8px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track .all {
    display: block;
    height: 100%;
    width: calc(var(--w) * 100%);
    background: var(--role-follower, var(--disk));
  }
  .track .led {
    display: block;
    height: 100%;
    width: calc(var(--w) * 100%);
    background: var(--role-leader, var(--accent));
  }
  .map {
    margin: var(--s3) 0 0;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0 0;
  }
  .sw {
    display: inline-block;
    width: 0.6rem;
    height: 0.6rem;
    border-radius: var(--r1);
    margin-right: var(--s1);
  }
  .shrink {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .shrink ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
  }
  @media (max-width: 700px) {
    .rh,
    .line,
    .rank:has(.gain) .rh,
    .rank:has(.gain) .line {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .rh {
      display: none;
    }
  }
</style>
