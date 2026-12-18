<script lang="ts">
  // The line of identity and the band of five tiles above the thread of a topic (Résumé, `view=fil`): charge, entering and leaving,
  // lag, size, balance. Nothing is computed here but wording and drawings: the model (`topicBand`) gives the figures and the tones, a
  // tile with nothing to show stays in its place with a dash and its reason. Each tile leads to the pane that details it.
  import type { Snippet } from 'svelte';
  import BandRow from '../../components/band/Band.svelte';
  import BandTile from '../../components/band/BandTile.svelte';
  import LevelMark from '../../components/band/LevelMark.svelte';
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
    cap,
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
    /** The level served for the object of the sheet: no tile is graver than it. */
    cap?: Niveau;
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

{#snippet gradient(gid: string, colour: string, horizontal = false)}
  <linearGradient id="{uid}-{gid}" x1="0" y1="0" x2={horizontal ? 1 : 0} y2={horizontal ? 0 : 1}>
    <stop offset="0" style="stop-color: var({colour}); stop-opacity: 0.95" />
    <stop offset="1" style="stop-color: var({colour}); stop-opacity: 0.35" />
  </linearGradient>
{/snippet}

{#snippet none(testid: string, name: string, reason: string, markTestid?: string, n?: Niveau)}
  <BandTile {testid} state="none" niveau={n} {markTestid}>
    {#snippet label()}{name}{/snippet}
    {#snippet sub()}{reason}{/snippet}
  </BandTile>
{/snippet}

<Identity {tools} id={band.identity} {topic} {base} {name} {keep} {at} {mute} />

<BandRow n={5} {cap} label={t('topic.fil.band.label')} testid="topic-indicators">
  <!-- Charge -->
  <BandTile
    testid="topic-tile-load"
    niveau={level(band.load.tone)}
    markTestid="topic-mark-produced"
    state={band.load.rate === null ? 'none' : undefined}
    value={band.load.rate !== null ? rateWords(band.load.rate) : undefined}
    valueTitle={windowHelp(producedOver)}
    valueWindow={producedOver}
    valueTestid="topic-produced-fig"
    rowTestid="topic-produced"
    subTitle={live && s.rate !== undefined ? usualHeadWords(s.usual?.rate, 'rate') || undefined : undefined}
    subTestid="topic-produced-sub"
    href={band.load.rate !== null ? goHref('messages') : undefined}
    goLabel={t('topic.fil.tile.load')}
    goTitle={t('topic.tab.messages')}
    goTestid="topic-go-produced">
    {#snippet label()}<Rate gesture="produced" text={t('topic.fil.tile.load')} over={producedOver} />{/snippet}
    {#snippet sub()}
      {#if band.load.rate === null}{t('topic.fil.tile.noFlow')}{:else}
        <span>{t('topic.fil.tile.loadWord')}</span>
        {#if trend}<span class="trend" data-testid="topic-produced-trend" role="img" aria-label={t(`frame.trend.${trend}`)}>{ARROW[trend]}</span>{/if}
        {#if live && s.rate !== undefined}<Deviation figure={s.usual?.rate} unit="rate" /><VolumeBytes said={topicVolume(s)} />{:else if !live && band.load.bytesRate !== null}<VolumeBytes said={topicVolume({ rate: band.load.rate, bytes_rate: band.load.bytesRate, compacted: s.compacted, mean_size: s.mean_size })} />{/if}
      {/if}
    {/snippet}
    {#snippet draw()}{#if spark && spark.cells.filter((v) => v !== null).length > 1}<Spark cells={spark.cells} from={spark.from} step={spark.step} w={48} h={28} fade testid="topic-produced-spark" />{/if}{/snippet}
  </BandTile>

  <!-- Entrant et sortant -->
  {#if band.flow}
    {@const fl = band.flow}
    <BandTile
      testid="topic-tile-flow"
      niveau={fl.reader ? level(fl.tone) : undefined}
      markTestid="topic-mark-read"
      value={fl.read === null ? '—' : rateWords(fl.read)}
      valueTitle={fl.read === null ? undefined : windowHelp(readOver)}
      valueWindow={readOver}
      valueTestid="topic-read-fig"
      rowTestid="topic-read"
      subTitle={fl.reader ?? undefined}
      href={fl.reader ? goHref('consumers') : undefined}
      goLabel={t('topic.fil.tile.flow')}
      goTitle={t('topic.tab.consumers')}
      goTestid="topic-go-read">
      {#snippet label()}{t('topic.fil.tile.flow')}{/snippet}
      {#snippet sub()}{fl.reader ? t('topic.fil.tile.readBy', { reader: fl.reader }) : t('topic.fil.tile.noReader')}{/snippet}
      {#snippet draw()}
        <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
          <defs>{@render gradient('fa', '--series-1', true)}{@render gradient('fb', '--series-2', true)}</defs>
          <rect x="0" y="4" width="48" height="8" rx="4" fill="url(#{uid}-fa)" />
          {#if flowRatio !== null}
            <rect x="0" y="16" width={Math.max(4, 48 * flowRatio)} height="8" rx="4" fill="url(#{uid}-fb)" />
          {:else}
            <rect x="0.5" y="16.5" width="47" height="7" rx="3.5" fill="none" stroke="var(--border)" stroke-dasharray="3 3" />
          {/if}
        </svg>
      {/snippet}
    </BandTile>
  {:else}
    {@render none('topic-tile-flow', t('topic.fil.tile.flow'), t('topic.fil.tile.noFlow'))}
  {/if}

  <!-- Retard -->
  {#if band.lag}
    {@const lg = band.lag}
    <BandTile
      testid="topic-tile-lag"
      niveau={level(lg.tone)}
      markTestid="topic-mark-lag"
      value={lagWords}
      rowTestid="topic-lag"
      subTitle={lg.worst?.group}
      href={goHref('consumers')}
      goLabel={t('topic.fil.tile.lag')}
      goTitle={t('topic.tab.consumers')}
      goTestid="topic-go-lag">
      {#snippet label()}{t('topic.fil.tile.lag')}{/snippet}
      {#snippet sub()}{lg.worst ? t('topic.fil.tile.worst', { group: lg.worst.group }) : t('topic.fil.tile.allUpTo')}{lg.worst && lg.upToDate ? ` · ${t('topic.fil.tile.othersUpTo', { n: num(lg.upToDate) })}` : ''}{/snippet}
      {#snippet draw()}
        <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
          <defs>{@render gradient('lo', '--ok')}{@render gradient('lw', '--warn')}{@render gradient('lb', '--bad')}</defs>
          {#each Array.from({ length: Math.min(lg.readers, 10) }, (_, i) => i) as i (i)}
            {@const w = Math.min(14, 44 / Math.min(lg.readers, 10) - 2)}
            {@const worst = i === 0 && lg.worst !== null}
            {@const h = worst ? 24 : 12}
            <rect x={i * (w + 2)} y={26 - h} width={w} height={h} rx="1.5" fill="url(#{uid}-{worst ? (lg.tone === 'bad' ? 'lb' : lg.tone === 'warn' ? 'lw' : 'lo') : 'lo'})" />
          {/each}
        </svg>
      {/snippet}
    </BandTile>
  {:else}
    {@render none('topic-tile-lag', t('topic.fil.tile.lag'), t('topic.fil.tile.noReader'))}
  {/if}

  <!-- Taille -->
  {#if !live}
    <BandTile testid="topic-tile-size" niveau={level(band.size.tone)} markTestid="topic-mark-live" value={t('reteff.liveShort')} rowTestid="topic-head-live" subTitle={t('reteff.head.live')}>
      {#snippet label()}{t('topic.fil.tile.size')}{/snippet}
      {#snippet sub()}{t('reteff.head.live')}{/snippet}
    </BandTile>
  {:else if band.size.copyBytes !== null}
    {@const z = band.size}
    <BandTile
      testid="topic-tile-size"
      niveau={level(z.tone)}
      markTestid="topic-mark-size"
      value={bytes(z.copyBytes)}
      rowTestid="topic-copy-size"
      rowTitle={t('reteff.head.size', { disk: bytes(s.bytes) })}
      subTitle={sizeSub}
      href={goHref('partitions')}
      goLabel={t('topic.fil.tile.size')}
      goTestid="topic-go-size">
      {#snippet label()}{t('topic.fil.tile.size')}{/snippet}
      {#snippet sub()}
        {#if z.messages !== null}
          <span class="kept" title={t('reteff.head.kept')} data-testid="topic-kept"><Info text={s.policy?.includes('compact') ? t('reteff.head.keptCompacted') : t('reteff.head.keptHelp')} />{t('topic.fil.tile.perCopy')} · <a href={goHref('messages')} title={t('reteff.head.kept')} data-testid="topic-go-kept">{approxCount(z.messages)} {t('topic.fil.tile.messages')}</a><LevelMark testid="topic-mark-kept" /></span>
        {:else}{t('topic.fil.tile.perCopy')}{/if}
      {/snippet}
      {#snippet draw()}
        <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
          <defs>{@render gradient('sg', '--series-4', true)}</defs>
          <rect x="0.5" y="9.5" width="47" height="9" rx="4.5" fill="none" stroke="var(--border)" stroke-dasharray={z.fill === null ? '3 3' : undefined}>
            <title>{z.fill === null ? '' : t('topic.fil.tile.fill', { pct: String(Math.round(z.fill * 100)) })}</title>
          </rect>
          {#if z.fill !== null}<rect x="1" y="10" width={Math.max(4, 46 * Math.min(1, z.fill))} height="8" rx="4" fill="url(#{uid}-sg)" />{/if}
        </svg>
      {/snippet}
    </BandTile>
  {:else}
    {@render none('topic-tile-size', t('topic.fil.tile.size'), t('topic.fil.tile.noSize'), 'topic-mark-size', level(band.size.tone))}
  {/if}

  <!-- Équilibre -->
  {#if band.balance}
    {@const b = band.balance}
    <BandTile
      testid="topic-tile-balance"
      niveau={level(b.tone)}
      markTestid="topic-mark-balance"
      value={b.heavy.length ? t('topic.fil.tile.heavy', { n: String(b.heavy.length), total: num(b.total) }) : t('topic.fil.tile.even')}
      subTitle={b.heavy.map((p) => `p${p}`).join(', ')}
      href={goHref('partitions')}
      goLabel={t('topic.fil.tile.balance')}
      goTestid="topic-go-balance">
      {#snippet label()}{t('topic.fil.tile.balance')}{/snippet}
      {#snippet sub()}{b.heavy.length && b.share !== null ? t('topic.fil.tile.heavySub', { n: String(Math.round(b.share * 100)) }) : t('topic.fil.tile.evenSub', { x: b.skew.toLocaleString(locale(), { maximumFractionDigits: 1 }) })}{/snippet}
      {#snippet draw()}
        <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
          <defs>{@render gradient('ba', '--series-1')}{@render gradient('bb', '--warn')}</defs>
          {#each sticks.slice(0, 48) as v, i (i)}
            {@const n = Math.min(sticks.length, 48)}
            {@const step = 48 / n}
            {@const h = sticksMax > 0 ? Math.max(1.5, (v / sticksMax) * 26) : 1.5}
            <rect x={i * step + step * 0.12} y={27 - h} width={Math.max(1, step * 0.76)} height={h} fill="url(#{uid}-{!parts.bands && i < b.heavy.length ? 'bb' : 'ba'})" />
          {/each}
        </svg>
      {/snippet}
    </BandTile>
  {:else}
    {@render none('topic-tile-balance', t('topic.fil.tile.balance'), balanceReason, 'topic-mark-balance')}
  {/if}
</BandRow>

<style>
  .kept {
    position: relative;
    z-index: 1;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .trend {
    margin-left: var(--s1);
    font-size: var(--t2);
  }
</style>
