<script lang="ts">
  // Broker › Description: where is it, what does it hold? The figures, then one drawing with the broker in the middle. This file reads,
  // and puts the parts together.
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import { snapshotJob } from '../../lib/export';
  import { rackTint } from '../../lib/groupDraw';
  import { api, type BrokerDetail, type ClusterMap, type LotCell } from '../../lib/api';
  import type { BrokerFlow } from '../../lib/api/brokerFlow';
  import { bytes, num, pct, sinceClock } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { topologyHref } from '../../lib/topology';
  import type { Way } from '../../lib/ways';
  import { groupsWay } from './description/floor';
  import { enc, router } from '../../lib/router.svelte';
  import { Poll } from '../../lib/poll.svelte';
  import Broker from './description/Broker.svelte';
  import Carried from './description/Carried.svelte';
  import { luParam, readAddress, translate, type Lu } from './description/address';
  import Detail from './description/Detail.svelte';
  import Ribbons from './description/Ribbons.svelte';
  import Sides from './description/Sides.svelte';
  import { lateOf } from './description/said';
  import { plan } from './description/plan';
  import { apartOf, topline, type Words } from './description/top';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    hrefOf,
    onside,
    onfoot,
    onways,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    map?: ClusterMap | null;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
    /** The broker is in the stop being simulated. */
    simLost?: boolean;
    /** Hands the detail of what is chosen to the column on the right, and its export to the foot. */
    onside?: (detail: Snippet | undefined) => void;
    onfoot?: (foot: Snippet | undefined) => void;
    /** The ways of the box at the bottom of the column. */
    onways: (ways: Way[]) => void;
  } = $props();

  $effect(() => {
    const old = translate(router.query);
    if (old) untrack(() => router.set(old, false));
  });

  const poll = new Poll();
  let flow = $state.raw<BrokerFlow | null>(null);
  // The slow readings: each fails by itself, and nothing waits for them.
  const slow = new Poll();
  let version = $state<string>();
  let settings = $state.raw<{ apart: number; waiting: number }>();
  let cell = $state.raw<LotCell>();
  $effect(() => {
    const [c, i, d] = [cluster, id, at];
    untrack(() => {
      [flow, version, settings, cell] = [null, undefined, undefined, undefined];
      poll.start(async (signal) => {
        const r = await api.brokerFlow(c, i, d, signal);
        if (!signal.aborted) flow = r;
      }, d === undefined);
      slow.start(
        async (signal) => {
          const now = d ?? Date.now();
          await Promise.allSettled([
            api.versions(c, now - 60_000, d === undefined ? 0 : d, signal).then((v) => (version = v.brokers?.find((b) => b.broker === i)?.spans?.at(-1)?.line || undefined)),
            api.brokerSettings(c, i, d, signal).then((s) => (settings = s.failed ? undefined : { apart: s.counts.apart ?? 0, waiting: s.counts.waiting ?? 0 })),
            api.brokerLot(c, 'broker', d, signal).then((l) => (cell = l.brokers?.find((b) => b.id === i)?.cells.bytes_in)),
          ]);
        },
        d === undefined,
        60_000,
      );
    });
    return () => (poll.stop(), slow.stop());
  });

  let across = $state(1440);
  let wide = $state(0);
  const words: Words = $derived({ t, tn, num, bytes, pct, since: (ms: number) => sinceClock(ms, at ?? Date.now()) });
  const peers = $derived(Math.max(0, (map?.racks.reduce((n, r) => n + r.machines.reduce((k, m) => k + m.brokers.length, 0), 0) ?? 1) - 1));
  const top = $derived(flow ? topline({ flow, broker, peers, version, settings, narrow: across < 1100, words }) : null);
  const hrefs = $derived<Record<string, string>>({ traffic: hrefOf('activity'), disk: hrefOf('replicas'), version: keep(`/c/${enc(cluster)}/versions`) });
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: hrefs[i.id] })));
  const apart = $derived(flow ? apartOf({ flow, broker, cell, words }) : null);
  const chosen = $derived(readAddress(router.query).lu);
  // A lost broker leads and copies nothing: no ribbon is drawn.
  const planOf = (w: number, h: number) => plan({ flow: broker.lost ? { ...flow!, rates: 'not_kept' } : flow!, w, h, chosen });
  const onpick = (lu: Lu) => router.set({ lu: luParam(lu) }, false);

  $effect(() => {
    if (!flow || !onside) return;
    untrack(() => (onside(detail), onfoot?.(exported)));
    return () => (onside(undefined), onfoot?.(undefined));
  });

  // Its consumer groups are a way out of the broker: in the box at the bottom of the column.
  $effect(() => {
    if (!flow) return;
    const total = flow.groups_total;
    const way: Way = {
      href: topologyHref(keep, `/c/${enc(cluster)}`, { side: 'brokers', pick: String(id) }),
      name: total && !flow.groups_partial ? tn('brst.side.groups', total, { n: num(total) }) : groupsWay(total, flow.groups_partial, { t, tn, num }),
      icon: 'people',
      under: flow.groups_late ? [{ text: tn('bdesc.detail.late', flow.groups_late), tone: 'bad' }] : undefined,
      testid: 'broker-to-topology',
    };
    untrack(() => onways([way]));
    return () => onways([]);
  });

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (!flow) return undefined;
    const out: { signe: Snippet; texte: string; ton?: 'bad' }[] = [];
    const add = (when: boolean, signe: Snippet, texte: string) => when && out.push({ signe, texte });
    const thresholds = () => add(flow!.disks.length > 0, limits, t('bdesc.legend.limits', { warn: pct(flow!.disk_limits.warn), bad: pct(flow!.disk_limits.bad) }));
    if (!flow.rows.length) {
      add(true, itself, t('bdesc.legend.itself'));
      thresholds();
      return out;
    }
    const drawn = flow.rates !== 'not_kept' && !broker.lost;
    const readers = flow.groups ?? [];
    add(drawn, written, t('bdesc.legend.written'));
    add(drawn && readers.some((g) => !lateOf(g)), readSign, t('bdesc.legend.read'));
    add(drawn && readers.some(lateOf), late, t('bdesc.legend.late'));
    add(drawn && flow.copied_in.length + flow.copied_out.length > 0, copied, t(wide < 1100 ? 'bdesc.legend.copiedShort' : 'bdesc.legend.copied'));
    add(drawn, thick, t('bdesc.legend.thick'));
    add(true, led, t('bdesc.legend.led'));
    add(true, copy, t('bdesc.legend.copy'));
    add(flow.rows.some((r) => r.hot), hot, t('bdesc.legend.hot'));
    add(true, place, t('bdesc.legend.place'));
    thresholds();
    return out;
  });
  /** What the drawing cannot say by itself, under it. */
  const notes = $derived.by(() => {
    if (!flow) return [];
    const unsized = !broker.lost && flow.rows.some((r) => r.size === undefined);
    return [
      at !== undefined && flow.groups ? t('bdesc.note.pastGroups') : '',
      at !== undefined && flow.sizes_estimated ? t('bdesc.note.sizesEstimated') : '',
      flow.rates_at && flow.rates !== 'not_kept' ? t('bdesc.note.ratesAt', { time: sinceClock(flow.rates_at, Date.now()) }) : '',
      flow.rates === 'not_kept' && flow.rates_kept_ms ? tn('bdesc.note.notKept', Math.round(flow.rates_kept_ms / 86_400_000)) : '',
      unsized ? t('bdesc.note.unsized') : '',
    ].filter(Boolean);
  });
  const rack = $derived(flow ? rackTint(broker.rack || null, flow.racks) : 'rackn');
</script>

{#snippet detail()}
  {#if flow}<Detail {flow} {broker} {id} {cluster} {at} {chosen} {map} />{/if}
{/snippet}

{#snippet exported()}
  <ExportButton
    {cluster}
    view={`broker-${id}-flow`}
    title={t('export.title.list')}
    {at}
    filters={{}}
    formats={[{ id: 'csv' }, { id: 'json' }]}
    start={(format, stamp) => snapshotJob({ cluster, view: `broker-${id}-flow`, at: stamp, filters: { broker: id }, format: format as 'csv' | 'json', items: () => flow!.rows.map(({ parts: _, hot: __, ...r }) => r) })}
  />
{/snippet}

{#snippet itself()}<Sign kind="chip" tint={rack} />{/snippet}
{#snippet written()}<Sign kind="flow" tint="produced" />{/snippet}
{#snippet readSign()}<Sign kind="flow" tint="read" />{/snippet}
{#snippet late()}<Sign kind="flow" tint="bad" />{/snippet}
{#snippet copied()}<Sign kind="flow" tint="plain" />{/snippet}
{#snippet thick()}<Sign kind="ribbon" />{/snippet}
{#snippet led()}<Sign kind="chip" tint={rack} />{/snippet}
{#snippet copy()}<Sign kind="frame" />{/snippet}
{#snippet hot()}<Sign kind="chip" tint="warn" />{/snippet}
{#snippet place()}<Sign kind="chip" tint="kept" />{/snippet}
{#snippet limits()}<svg width="10" height="14" aria-hidden="true"><path d="M2 0v14" style:stroke="var(--warn)" stroke-width="2" /><path d="M8 0v14" style:stroke="var(--bad)" stroke-width="2" /></svg>{/snippet}


<section aria-label={t('phys.broker.pane.description')} data-testid="broker-description">
  <div bind:clientWidth={across}>{#if top}<Indicators testid="broker-description-top" verdict={top.verdict} {items} />{/if}</div>
  {#if flow && poll.status === 'failed'}
    <p class="failed" role="alert">{flow.at ? t('bdesc.failedSince', { time: sinceClock(flow.at, Date.now()) }) : t('bdesc.failed')} <button type="button" class="act" onclick={() => poll.reload()}>{t('bdesc.retry')}</button></p>
  {/if}
  <Card testid="broker-description-card" plein legende={legend}>
    {#if !flow}
      {#if poll.status === 'failed' || poll.status === 'notfound' || poll.status === 'nodata'}
        <Empty testid="broker-description-failed" phrase={t('bdesc.failed')} action={{ texte: t('bdesc.retry'), testid: 'broker-description-retry', onclick: () => poll.reload() }} />
      {:else}
        <Empty testid="broker-description-reading" phrase={t('bdesc.reading')} />
      {/if}
    {:else}
      <DrawDefs />
      <div class="drawing" data-testid="broker-description-drawing" bind:clientWidth={wide}>
        <DrawBox label={t('bdesc.label', { id })} minH={planOf(Math.max(900, wide), 0).minH}>
          {#snippet children(w, h)}
            {@const p = planOf(w, h)}
            <Broker {p} flow={flow!} {broker} {id} {cluster} {map} {apart} {chosen} {onpick} />
            <Carried {p} flow={flow!} rack={broker.rack || null} lost={!!broker.lost} {chosen} {onpick} />
            <Ribbons {p} past={at !== undefined} />
            <Sides {p} flow={flow!} {chosen} {onpick} />
            <text class="m" x={p.x.b0} y="22">{t('bdesc.head.broker')}</text>
          {/snippet}
        </DrawBox>
        {#each notes as n (n)}<p class="note" data-testid="broker-description-note">{n}</p>{/each}
      </div>
    {/if}
  </Card>
</section>

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  /* The card takes the height left only where the screen holds in the window; else, or under an open form, the page scrolls. */
  @media (min-width: 1101px) and (min-height: 700px) {
    :global(:where(:root):not([data-page-gesture])) section {
      flex: 1 1 0;
      min-height: 0;
    }
    :global(:where(:root):not([data-page-gesture])) section > :global(:last-child) {
      flex: 1 1 0;
      min-height: 0;
    }
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .note {
    flex: none;
    margin: var(--s1) 0;
    padding: 0 var(--s3);
    color: var(--muted);
    font-size: var(--t2);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
