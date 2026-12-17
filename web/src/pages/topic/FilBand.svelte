<script lang="ts">
  // The line of identity and the band of five tiles above the thread of a topic (Résumé, `view=fil`): charge, entering and leaving,
  // lag, size, balance. Nothing is computed here but wording and drawings: the model (`topicBand`) gives the figures and the tones, a
  // tile with nothing to show stays in its place with a dash and its reason. Each tile leads to the pane that details it.
  import type { Snippet } from 'svelte';
  import Deviation from '../../components/Deviation.svelte';
  import Identity from './Identity.svelte';
  import Info from '../../components/Info.svelte';
  import { usualHeadWords } from '../../lib/usualWords';
  import Rate from '../../components/Rate.svelte';
  import Spark from '../../components/Spark.svelte';
  import VolumeBytes from '../../components/VolumeBytes.svelte';
  import type { TopicDetail } from '../../lib/api';
  import { rateWords, windowHelp, type RateWindow } from '../../lib/flow';
  import { bytes, duration, locale, num } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { t, tn } from '../../lib/i18n';
  import { approxCount } from '../../lib/retentionEffective';
  import { enc } from '../../lib/router.svelte';
  import type { Band, Tone } from '../../lib/topicFilBand';
  import type { Partitions } from '../../lib/topicFil';
  import { topicVolume } from '../../lib/volume';

  let {
    tools,
    band,
    topic,
    parts,
    base,
    name,
    keep,
    at,
    producedOver,
    mute,
    trend,
    spark,
  }: {
    /** The tools of the page, on the right of the line of identity. */
    tools?: Snippet;
    band: Band;
    topic: TopicDetail;
    parts: Partitions;
    base: string;
    name: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    producedOver: RateWindow;
    /** Set when the source is silent: every mark says « sans état ». */
    mute: boolean;
    trend: 'up' | 'down' | 'flat' | undefined;
    spark: { cells: (number | null)[]; from: number; step: number } | null;
  } = $props();

  const uid = $props.id();
  const s = $derived(topic.summary);
  const live = $derived(at === undefined);
  /** What the followed group reads is the rate of the flow: its sliding window now, a slice of 5 minutes at a past date. */
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  const ARROW = { up: '↑', down: '↓', flat: '→' };
  const goHref = (pane: string) => keep(`${base}/t/${enc(name)}`, { tab: pane });
  const level = (tone: Tone | undefined): Niveau | undefined => (mute ? 'mute' : tone ? tone : undefined);

  const id = $derived(band.identity);

  // ---- The tiles ----
  const flowRatio = $derived(band.flow && band.flow.read !== null && band.flow.produced !== null && band.flow.produced > 0 ? Math.min(1, band.flow.read / band.flow.produced) : null);
  const lagWords = $derived.by(() => {
    const w = band.lag?.worst;
    if (!w) return t('topic.fil.upToDate');
    if (w.seconds !== null) return duration(w.seconds * 1000);
    return w.messages === null ? '—' : tn('flow.lag', w.messages);
  });
  const sizeSub = $derived.by(() => {
    const z = band.size;
    const limit = z.noSizeLimit && z.noTimeLimit ? t('topic.fil.tile.noLimit') : z.noSizeLimit ? t('topic.fil.tile.noSizeLimit') : z.limitMs !== null ? duration(z.limitMs) : '';
    return [t('topic.fil.tile.perCopy'), z.messages !== null ? `${approxCount(z.messages)} ${t('topic.fil.tile.messages')}` : '', limit].filter(Boolean).join(' · ');
  });
  const sticks = $derived.by<number[]>(() => {
    if (parts.bands) return parts.bands.map((b) => { const v = b.cells.filter((c): c is number => c !== null); return v.length ? v.reduce((a, c) => a + c, 0) / v.length : 0; });
    return parts.rows.map((r) => r.mean ?? 0);
  });
  const sticksMax = $derived(Math.max(0, ...sticks));
  const balanceReason = $derived(id.partitions < 2 ? t('topic.fil.tile.onePart') : t('topic.fil.tile.noMedian'));
</script>

{#snippet shape(n: Niveau)}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    {#if n === 'ok'}
      <circle cx="6" cy="6" r="5" fill="currentColor" />
    {:else if n === 'warn'}
      <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
    {:else if n === 'bad'}
      <rect x="1" y="1" width="10" height="10" fill="currentColor" />
    {:else}
      <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
    {/if}
  </svg>
{/snippet}

{#snippet mark(mid: string, n: Niveau | undefined)}
  <span class="mark {n ?? ''}" data-testid="topic-mark-{mid}" data-niveau={n} title={n ? t(`frame.state.${n}`) : undefined} role={n ? 'img' : undefined} aria-label={n ? t(`frame.state.${n}`) : undefined}>{#if n}{@render shape(n)}{/if}</span>
{/snippet}

{#snippet gradient(gid: string, colour: string, horizontal = false)}
  <linearGradient id="{uid}-{gid}" x1="0" y1="0" x2={horizontal ? 1 : 0} y2={horizontal ? 0 : 1}>
    <stop offset="0" style="stop-color: var({colour}); stop-opacity: 0.95" />
    <stop offset="1" style="stop-color: var({colour}); stop-opacity: 0.35" />
  </linearGradient>
{/snippet}

<Identity {tools} id={band.identity} {topic} {base} {name} {keep} {at} {mute} />

<div class="tiles" aria-label={t('topic.fil.band.label')} data-testid="topic-indicators">
  <!-- Charge -->
  <div class="tile ind {band.load.tone}" data-testid="topic-tile-load">
    <div class="cap"><span class="name"><Rate gesture="produced" text={t('topic.fil.tile.load')} over={producedOver} /></span>{@render mark('produced', level(band.load.tone))}</div>
    {#if band.load.rate !== null}
      <div class="row" data-testid="topic-produced">
        <div class="main">
          <b class="fig" title={windowHelp(producedOver)} data-window={producedOver} data-testid="topic-produced-fig">{rateWords(band.load.rate)}</b>
          <span class="sub" title={live && s.rate !== undefined ? usualHeadWords(s.usual?.rate, 'rate') || undefined : undefined} data-testid="topic-produced-sub">
            <span>{t('topic.fil.tile.loadWord')}</span>
            {#if trend}<span class="trend" data-testid="topic-produced-trend" role="img" aria-label={t(`frame.trend.${trend}`)}>{ARROW[trend]}</span>{/if}
            {#if live && s.rate !== undefined}<Deviation figure={s.usual?.rate} unit="rate" /><VolumeBytes said={topicVolume(s)} />{:else if !live && band.load.bytesRate !== null}<VolumeBytes said={topicVolume({ rate: band.load.rate, bytes_rate: band.load.bytesRate, compacted: s.compacted, mean_size: s.mean_size })} />{/if}
          </span>
        </div>
        {#if spark && spark.cells.filter((v) => v !== null).length > 1}<span class="draw"><Spark cells={spark.cells} from={spark.from} step={spark.step} w={48} h={28} fade testid="topic-produced-spark" /></span>{/if}
      </div>
      <a class="go over" href={goHref('messages')} aria-label={t('topic.fil.tile.load')} title={t('topic.tab.messages')} data-testid="topic-go-produced">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub">{t('topic.fil.tile.noFlow')}</span></div></div>
    {/if}
  </div>

  <!-- Entrant et sortant -->
  <div class="tile ind {band.flow?.tone ?? ''}" data-testid="topic-tile-flow">
    <div class="cap"><span class="name">{t('topic.fil.tile.flow')}</span>{#if band.flow?.reader}{@render mark('read', level(band.flow.tone))}{/if}</div>
    {#if band.flow}
      {@const fl = band.flow}
      <div class="row" data-testid={'topic-read'}>
        <div class="main">
          <b class="fig" class:none={fl.read === null} title={fl.read === null ? undefined : windowHelp(readOver)} data-window={readOver} data-testid="topic-read-fig">{fl.read === null ? '—' : rateWords(fl.read)}</b>
          <span class="sub" title={fl.reader ?? undefined}>{fl.reader ? t('topic.fil.tile.readBy', { reader: fl.reader }) : t('topic.fil.tile.noReader')}</span>
        </div>
        <svg class="draw" width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
          <defs>{@render gradient('fa', '--series-1', true)}{@render gradient('fb', '--series-2', true)}</defs>
          <rect x="0" y="4" width="64" height="8" rx="4" fill="url(#{uid}-fa)" />
          {#if flowRatio !== null}
            <rect x="0" y="16" width={Math.max(4, 64 * flowRatio)} height="8" rx="4" fill="url(#{uid}-fb)" />
          {:else}
            <rect x="0.5" y="16.5" width="63" height="7" rx="3.5" fill="none" stroke="var(--border)" stroke-dasharray="3 3" />
          {/if}
        </svg>
      </div>
      {#if fl.reader}<a class="go over" href={goHref('consumers')} aria-label={t('topic.fil.tile.flow')} title={t('topic.tab.consumers')} data-testid="topic-go-read">↗</a>{/if}
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub">{t('topic.fil.tile.noFlow')}</span></div></div>
    {/if}
  </div>

  <!-- Retard -->
  <div class="tile ind {band.lag?.tone ?? ''}" data-testid="topic-tile-lag">
    <div class="cap"><span class="name">{t('topic.fil.tile.lag')}</span>{#if band.lag}{@render mark('lag', level(band.lag.tone))}{/if}</div>
    {#if band.lag}
      {@const lg = band.lag}
      <div class="row" data-testid="topic-lag">
        <div class="main">
          <b class="fig">{lagWords}</b>
          <span class="sub" title={lg.worst?.group}>{lg.worst ? t('topic.fil.tile.worst', { group: lg.worst.group }) : t('topic.fil.tile.allUpTo')}{lg.worst && lg.upToDate ? ` · ${t('topic.fil.tile.othersUpTo', { n: num(lg.upToDate) })}` : ''}</span>
        </div>
        <svg class="draw" width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
          <defs>{@render gradient('lo', '--ok')}{@render gradient('lw', '--warn')}{@render gradient('lb', '--bad')}</defs>
          {#each Array.from({ length: Math.min(lg.readers, 10) }, (_, i) => i) as i (i)}
            {@const w = Math.min(14, 60 / Math.min(lg.readers, 10) - 2)}
            {@const worst = i === 0 && lg.worst !== null}
            {@const h = worst ? 24 : 12}
            <rect x={i * (w + 2)} y={26 - h} width={w} height={h} rx="1.5" fill="url(#{uid}-{worst ? (lg.tone === 'bad' ? 'lb' : lg.tone === 'warn' ? 'lw' : 'lo') : 'lo'})" />
          {/each}
        </svg>
      </div>
      <a class="go over" href={goHref('consumers')} aria-label={t('topic.fil.tile.lag')} title={t('topic.tab.consumers')} data-testid="topic-go-lag">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub">{t('topic.fil.tile.noReader')}</span></div></div>
    {/if}
  </div>

  <!-- Taille -->
  <div class="tile ind {band.size.tone}" data-testid="topic-tile-size">
    <div class="cap"><span class="name">{t('topic.fil.tile.size')}</span>{@render mark(live ? 'size' : 'live', level(band.size.tone))}</div>
    {#if !live}
      <div class="row" data-testid="topic-head-live"><div class="main"><b class="fig none">{t('reteff.liveShort')}</b><span class="sub" title={t('reteff.head.live')}>{t('reteff.head.live')}</span></div></div>
    {:else if band.size.copyBytes !== null}
      {@const z = band.size}
      <div class="row" title={t('reteff.head.size', { disk: bytes(s.bytes) })} data-testid="topic-copy-size">
        <div class="main">
          <b class="fig">{bytes(z.copyBytes)}</b>
          <span class="sub" title={sizeSub}>
            {#if z.messages !== null}
              <span class="kept" title={t('reteff.head.kept')} data-testid="topic-kept"><Info text={s.policy?.includes('compact') ? t('reteff.head.keptCompacted') : t('reteff.head.keptHelp')} />{t('topic.fil.tile.perCopy')} · <a href={goHref('messages')} title={t('reteff.head.kept')} data-testid="topic-go-kept">{approxCount(z.messages)} {t('topic.fil.tile.messages')}</a>{@render mark('kept', level(undefined))}</span>
            {:else}{t('topic.fil.tile.perCopy')}{/if}
          </span>
        </div>
        <svg class="draw" width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
          <defs>{@render gradient('sg', '--series-4', true)}</defs>
          <rect x="0.5" y="9.5" width="63" height="9" rx="4.5" fill="none" stroke="var(--border)" stroke-dasharray={z.fill === null ? '3 3' : undefined}>
            <title>{z.fill === null ? '' : t('topic.fil.tile.fill', { pct: String(Math.round(z.fill * 100)) })}</title>
          </rect>
          {#if z.fill !== null}<rect x="1" y="10" width={Math.max(4, 62 * Math.min(1, z.fill))} height="8" rx="4" fill="url(#{uid}-sg)" />{/if}
        </svg>
      </div>
      <a class="go over" href={goHref('partitions')} aria-label={t('topic.fil.tile.size')} title={t('topic.tab.partitions')} data-testid="topic-go-size">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub">{t('topic.fil.tile.noSize')}</span></div></div>
    {/if}
  </div>

  <!-- Équilibre -->
  <div class="tile ind {band.balance?.tone ?? ''}" data-testid="topic-tile-balance">
    <div class="cap"><span class="name">{t('topic.fil.tile.balance')}</span>{@render mark('balance', band.balance ? level(band.balance.tone) : undefined)}</div>
    {#if band.balance}
      {@const b = band.balance}
      <div class="row">
        <div class="main">
          <b class="fig">{b.heavy.length ? t('topic.fil.tile.heavy', { n: String(b.heavy.length), total: num(b.total) }) : t('topic.fil.tile.even')}</b>
          <span class="sub" title={b.heavy.map((p) => `p${p}`).join(', ')}>{b.heavy.length && b.share !== null ? t('topic.fil.tile.heavySub', { n: String(Math.round(b.share * 100)) }) : t('topic.fil.tile.evenSub', { x: b.skew.toLocaleString(locale(), { maximumFractionDigits: 1 }) })}</span>
        </div>
        <svg class="draw" width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
          <defs>{@render gradient('ba', '--series-1')}{@render gradient('bb', '--warn')}</defs>
          {#each sticks.slice(0, 64) as v, i (i)}
            {@const n = Math.min(sticks.length, 64)}
            {@const step = 64 / n}
            {@const h = sticksMax > 0 ? Math.max(1.5, (v / sticksMax) * 26) : 1.5}
            <rect x={i * step + step * 0.12} y={27 - h} width={Math.max(1, step * 0.76)} height={h} fill="url(#{uid}-{!parts.bands && i < b.heavy.length ? 'bb' : 'ba'})" />
          {/each}
        </svg>
      </div>
      <a class="go over" href={goHref('partitions')} aria-label={t('topic.fil.tile.balance')} title={t('topic.tab.partitions')} data-testid="topic-go-balance">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub">{balanceReason}</span></div></div>
    {/if}
  </div>
</div>

<style>
  .go {
    text-decoration: none;
    font-size: var(--t2);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  @media (max-width: 900px) {
    .tiles {
      grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    }
  }
  .tile {
    --tone: var(--border);
    position: relative;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    min-height: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--tile-border);
    border-left: 3px solid var(--tone);
    border-radius: var(--r2);
    background: linear-gradient(135deg, color-mix(in srgb, var(--tone) 9%, var(--panel)), var(--panel) 70%);
  }
  .tile.ok {
    --tone: var(--ok);
  }
  .tile.warn {
    --tone: var(--warn);
  }
  .tile.bad {
    --tone: var(--bad);
  }
  .cap {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding-right: var(--s4);
    font-size: var(--t1);
    color: var(--muted);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mark {
    display: inline-flex;
    order: -1;
  }
  .mark.ok {
    color: var(--ok);
  }
  .mark.warn {
    color: var(--warn);
  }
  .mark.bad {
    color: var(--bad);
  }
  .mark.mute {
    color: var(--muted);
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
  }
  .main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1;
  }
  .row .fig {
    font-size: var(--t4);
    font-weight: 600;
    line-height: 1.25;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .row .fig.none {
    color: var(--muted);
    font-weight: 400;
  }
  .trend {
    margin-left: var(--s1);
    font-size: var(--t2);
    font-weight: 400;
  }
  .sub {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub :global(.vol) {
    color: var(--text);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  svg.draw {
    flex: none;
    width: 48px;
    height: auto;
  }
  span.draw {
    flex: none;
  }
  .kept {
    position: relative;
    z-index: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The whole tile leads to its pane: the arrow in the corner stretches over it, what has its own action stays above. */
  .go.over {
    position: absolute;
    inset: 0;
    font-size: var(--t1);
    text-align: right;
    padding: var(--s1) var(--s2);
    color: var(--muted);
  }
  .go.over:hover {
    color: var(--text);
  }
  .tile :global(.dev),
  .tile :global(.vol),
  .tile :global(.rate) {
    position: relative;
    z-index: 1;
  }
</style>
