<script lang="ts">
  import WayLines from '../../components/moves/WayLines.svelte';
  // A move started elsewhere: the drawing of what gives and receives, its partitions beside it, and, while a job runs, one line that
  // leads to it. The gestures are those of the choice panel, which the screen opens.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { Outside } from '../../lib/api/outside';
  import type { MoveJob } from '../../lib/api/actions';
  import { bytes, num, shortTime, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { router } from '../../lib/router.svelte';
  import Drawing from './Drawing.svelte';
  import { outsideCut, outsideDrawing, outsideStale } from './outsideModel';

  let {
    part,
    cluster,
    base,
    keep,
    outside,
    canAct,
    onchoose,
    failedSince = null,
  }: {
    part: 'main' | 'side' | 'beside';
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    outside: Outside;
    canAct: boolean;
    onchoose: () => void;
    /** When the screen last read, once it no longer does (ms). */
    failedSince?: number | null;
  } = $props();

  const stale = $derived(outsideStale(outside, Date.now(), failedSince));
  const dated = $derived(stale === undefined ? '' : t('movesp.since', { time: timeOfDay(stale) }));
  const under = $derived(outside.moves.flatMap((m) => m.parts.map((p) => ({ ...p, topic: m.topic }))));
  const drawing = $derived(part === 'main' ? outsideDrawing(outside) : null);
  const rate = $derived(Math.max(0, ...outside.brokers.flatMap((b) => [b.leader ?? 0, b.follower ?? 0])));
  const job = $derived({ id: 0, cluster, kind: 'placement.move', target: '', state: 'running', rate: rate || undefined, created: outside.since_ms ?? 0 } as unknown as MoveJob);
  const head = $derived({ title: t('movesp.away.title'), sub: outside.since_ms ? t('movesp.seenSince', { time: shortTime(outside.since_ms) }) : '' });
  const throttles = $derived(outside.brokers.length > 0 || outside.throttle_topics > 0);
  const topics = $derived(outside.moves.map((m) => m.topic).join(', '));
  type Under = (typeof under)[number];
  const columns: Column<Under>[] = [
    { id: 'topic', label: t('movesp.lead.partition'), text: (p) => `${p.topic} p${p.partition}` },
    { id: 'from', label: t('movesp.away.leaves'), text: (p) => (p.removing ?? []).join(', ') },
    { id: 'to', label: t('movesp.away.joins'), text: (p) => (p.adding ?? []).join(', ') },
    { id: 'size', label: t('movesp.away.size'), text: (p) => (p.size === undefined ? '—' : bytes(p.size)), num: true },
  ];
  const arrow = (from: number[], to: number[]) => `${from.join(', ') || '+'} → ${to.join(', ') || '−'}`;
</script>

{#snippet partition(p: Under)}<Broken text={p.topic} /> p{p.partition}{/snippet}

{#if part === 'beside'}
  <div class="beside" data-testid="moves-beside">
    <span>
      <b>{t('outside.title')}</b>&nbsp;:
      {[
        outside.move_partitions ? tn('movesp.away.beside', outside.move_partitions, { topics }) : '',
        throttles ? t('outside.throttled', { brokers: tn('outside.brokers', outside.brokers_total ?? outside.brokers.length), topics: tn('outside.topics', outside.throttle_topics) }) : '',
      ].filter(Boolean).join(' · ')}
      {#if dated}<em data-testid="moves-outside-stale">· {dated}</em>{/if}
    </span>
    <button class="act sm" onclick={onchoose} data-testid="moves-beside-see">{t('movesp.away.see')}</button>
  </div>
{:else if part === 'side'}
  <section class="side" data-testid="moves-outside-side">
    <h2>{tn('movesp.away.parts', outside.move_partitions)}</h2>
    {#if dated}<p class="muted small" data-testid="moves-outside-stale">{dated}</p>{/if}
    <WayLines ways={under.map((p) => ({ href: keep(`${base}/t/${encodeURIComponent(p.topic)}`, { tab: 'partitions' }), name: `${p.topic} p${p.partition}`, count: arrow(p.removing ?? [], p.adding ?? []) }))} />
    <dl>
      {#if outside.move_partitions > under.length}
        <dt>{t('movesp.away.others')}</dt>
        <dd>{num(outside.move_partitions - under.length)}</dd>
      {/if}
      {#if outside.since_ms}
        <dt>{t('movesp.away.arrived')}</dt>
        <dd>{num(outside.arrived ?? 0)}</dd>
      {/if}
    </dl>
    {#if canAct}<button class="act danger" onclick={onchoose} data-testid="moves-outside-choose">{t('movesp.away.cancel')}</button>{:else}<button class="act" onclick={onchoose} data-testid="moves-outside-choose">{t('movesp.away.see')}</button>{/if}
  </section>
{:else}
  <section class="panel zone main" data-testid="move-outside-drawing">
    {#if drawing && drawing.model.pairs.length}
      <Drawing {job} model={drawing.model} progress={drawing.progress} picked={null} silent={stale} onpick={(id) => router.go(keep(`${base}/b/${id}`))} {head} />
    {:else}
      <!-- Without the brokers of the server, the partitions are told as they are. -->
      {#if dated}<p class="muted small" data-testid="moves-outside-stale">{dated}</p>{/if}
      <DataTable testid="move-outside-table" rows={under} name={partition} cle={(p) => `${p.topic}/${p.partition}`} sort="" down={false} onsort={() => {}} {columns} />
    {/if}
    {#if outsideCut(outside)}<p class="muted small" data-testid="move-outside-cut">{tn('movesp.away.cut', outside.move_partitions, { shown: num(under.length) })}</p>{/if}
  </section>
{/if}

<style>
  .beside {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
    padding: var(--s1) var(--s3);
    border: 1px solid var(--warn);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t2);
  }
  .beside span {
    flex: 1;
    min-width: 0;
  }
  .main {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .side h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  dt {
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
</style>
