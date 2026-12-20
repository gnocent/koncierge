<script lang="ts">
  // The band of five tiles under the line of identity of a consumer group (Résumé, `fil=1`): charge, entering and leaving, lag, size,
  // balance. Nothing is computed here but wording and drawings: the model (`groupBand`) gives the figures and the tones, a tile with
  // nothing to show stays in its place with a dash and its reason. Each tile leads to the pane that details it (`href(key)`, the keys
  // of `groupIndicators`). An unknown figure is « — », never 0.
  import BandRow from '../../components/band/Band.svelte';
  import BandTile from '../../components/band/BandTile.svelte';
  import Deviation from '../../components/Deviation.svelte';
  import Rate from '../../components/Rate.svelte';
  import Spark from '../../components/Spark.svelte';
  import PinButton from '../../components/dashboard/PinButton.svelte';
  import type { DashboardBlock, UsualFigure } from '../../lib/api';
  import { duration, num, timeOfDay } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { rateWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import type { GroupBand, Tone } from '../../lib/groupFilBand';
  import type { GroupSummaryFigures } from '../../lib/groupSummary';
  import type { GroupTargetModel } from '../../lib/groupTarget';

  let {
    cap,
    band,
    figures,
    href,
    live,
    usual,
    balanceSerie = null,
    target = null,
    pin,
  }: {
    band: GroupBand;
    figures: GroupSummaryFigures;
    /** Where each tile is told: `read`, `produced`, `lag`, `delay`, `balance`, `orphans`. */
    href: (key: string) => string;
    /** False in a view at a past date: the size tile then says it cannot be told. */
    live: boolean;
    /** What the group usually reads at this hour (`summary.usual.read`): the gap shown beside the load. */
    usual?: UsualFigure;
    /** The spread between members over time (max / min of their rates), told by the thread. */
    balanceSerie?: { cells: (number | null)[]; from: number; step: number } | null;
    /** A group of the consumer protocol (Kafka 4.x) that is still moving its assignment: its balance tile shows what each member holds against what it aims for. */
    target?: GroupTargetModel | null;
    /** The level served for the object of the sheet: no tile is graver than it. */
    cap?: Niveau;
    /** The group of the sheet: in the live view, the Load and Lag tiles carry a pin to its dashboard. */
    pin?: { cluster: string; group: string };
  } = $props();

  const pinBlock = (measure: string): DashboardBlock => ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [pin!.cluster], object: 'group', selection: { mode: 'names', names: [pin!.group] }, measure, reduce: 'each', window: 'now' }) as DashboardBlock;

  const uid = $props.id();
  const level = (tone: Tone | undefined): Niveau | undefined => (tone ? tone : undefined);

  // ---- Charge, entering and leaving ----
  const readSerie = $derived(figures.read?.serie);
  const flowRatio = $derived(band.flow && band.flow.read !== null && band.flow.produced !== null && band.flow.produced > 0 ? Math.min(1, band.flow.read / band.flow.produced) : null);
  const gapWords = $derived.by(() => {
    const g = band.flow?.gap;
    if (g === null || g === undefined) return '';
    if (Math.abs(g) < 0.5) return t('group.band.gapNone');
    return t(g > 0 ? 'group.band.gapLag' : 'group.band.gapDrain', { n: rateWords(Math.abs(g)) });
  });

  // ---- Lag ----
  const lg = $derived(band.lag);
  const delayWords = $derived(lg && lg.seconds !== null ? (lg.seconds < 1 ? t('group.sum.delayNone') : duration(lg.seconds * 1000)) : '—');
  const lagMessages = $derived.by(() => {
    if (!lg || lg.messages === null) return '—';
    return lg.messages === 0 && lg.beyond ? t('group.band.lagBeyond') : tn('unit.messages', lg.messages);
  });
  const peakWords = $derived.by(() => {
    const p = lg?.peak;
    const s = figures.delaySerie ?? figures.lagSerie;
    if (!p || !s) return '';
    const v = p.unit === 'seconds' ? (p.value < 1 ? t('group.sum.delayNone') : duration(p.value * 1000)) : tn('unit.messages', Math.round(p.value));
    return t('group.band.peak', { v, at: timeOfDay((s.from + p.column * s.step) * 1000) });
  });
  const catchWords = $derived.by(() => {
    const c = lg?.catchup;
    if (!c) return '';
    if (c.state === 'eta' && c.etaMs !== null) return t('group.band.catchEta', { d: duration(c.etaMs) });
    if (c.state === 'never') return t('catchup.never');
    if (c.state === 'keeping_pace') return t('catchup.keepingPaceShort');
    return '';
  });
  const refWords = $derived(lg?.ref ? t(lg.ref.source === 'usual' ? 'group.sum.delayUsual' : 'group.sum.delayMean') : '');
  const lagSpark = $derived(figures.delaySerie ?? figures.lagSerie);
  const hasCurve = (s: { cells: (number | null)[] } | undefined) => !!s && s.cells.filter((v) => v !== null).length > 1;
  const producedSerie = $derived(figures.produced?.serie);
  // The size is the lag in messages: it gets its own curve only when the lag tile draws the delay (else it would be the same curve twice).
  const sizeSpark = $derived(figures.delaySerie ? figures.lagSerie : undefined);

  // ---- Size, balance ----
  const bl = $derived(band.balance);
  const balanceWord = $derived.by(() => {
    if (!bl) return '';
    if (bl.code === 'idle') return t('group.band.balance.idle');
    if (bl.code === 'not_applicable') return t('group.band.balance.notApplicable');
    return t(`group.sum.balance.${bl.code}`);
  });
  const balanceNumbers = $derived.by(() => {
    if (!bl || bl.min === null || bl.max === null) return '';
    const p = { min: num(Math.round(bl.min)), max: num(Math.round(bl.max)) };
    // The ratio written after « de min à max » is the one of these two figures (as the members lane says it), not the share of the
    // busiest member over the fair one (`worstX`), which read as a wrong division here.
    const x = bl.min > 0 ? bl.max / bl.min : null;
    return x !== null ? t('group.band.balanceRangeX', { ...p, x: num(Math.round(x * 10) / 10) }) : t('group.band.balanceRange', p);
  });
  // A group still converging: the figures of the tile are the partitions held by each member and the ones it aims for (the target), not the rates.
  const moving = $derived(target !== null && !target.stable ? target : null);
  const aims = $derived((moving?.members ?? []).map((m) => m.kept + m.await));
  const movingWords = $derived(moving ? moving.members.map((m) => m.held).join(' · ') : '');
  const movingSub = $derived(!moving ? '' : aims.every((a) => a === aims[0]) ? t('group.target.balance.aim', { n: aims[0] }) : t('group.target.balance.aims', { list: aims.join(' · ') }));
  // Bars on a 58 x 34 box: held and kept in the colour of the charter, to give back hatched, awaited dotted, the aim as a dotted line.
  const eq = $derived.by(() => {
    if (!moving) return null;
    const ms = moving.members;
    const top = Math.max(1, ...ms.map((m) => Math.max(m.held, m.kept + m.await)));
    const unit = 27.6 / top;
    const step = Math.min(14, 52 / ms.length);
    const w = Math.max(2, Math.min(10, step - 4));
    const aim = aims.every((a) => a === aims[0]) ? 32 - aims[0] * unit : null;
    return { unit, step, w, aim, ms };
  });
  const balanceRatio = $derived(bl && bl.min !== null && bl.max !== null && bl.max > 0 ? Math.min(1, bl.min / bl.max) : null);
</script>

{#snippet lagPin()}<PinButton compact testid="group-pin-lag" block={pinBlock('group_delay')} />{/snippet}

{#snippet orphansLink()}
  {#if figures.orphans !== undefined}<a class="orphans" href={href('orphans')} title={t('group.orphansHelp')} data-testid="group-summary-orphans">{tn('group.band.orphans', figures.orphans)}</a>{/if}
{/snippet}

{#snippet gradient(gid: string, colour: string, horizontal = false)}
  <linearGradient id="{uid}-{gid}" x1="0" y1="0" x2={horizontal ? 1 : 0} y2={horizontal ? 0 : 1}>
    <stop offset="0" style="stop-color: var({colour}); stop-opacity: 0.95" />
    <stop offset="1" style="stop-color: var({colour}); stop-opacity: 0.35" />
  </linearGradient>
{/snippet}

<BandRow n={5} {cap} label={t('group.band.label')} testid="group-summary-band">
  <!-- Charge -->
  <BandTile
    testid="group-tile-load"
    niveau={level(band.load.tone)}
    markTestid="group-mark-load"
    state={band.load.rate === null ? 'none' : undefined}
    value={band.load.rate !== null ? `${rateWords(band.load.rate)} ${t('group.band.loadRead')}` : undefined}
    valueTestid={band.load.rate !== null ? 'group-load-fig' : 'group-summary-read'}
    href={band.load.rate !== null ? href('read') : undefined}
    goLabel={t('group.band.load')}
    goTitle={t('group.sum.readTip')}
    goTestid="group-summary-read">
    {#snippet corner()}{#if live && pin && band.load.rate !== null}<PinButton compact testid="group-pin-load" block={pinBlock('group_read')} />{/if}{/snippet}
    {#snippet label()}<Rate gesture="read" text={t('group.band.load')} over={live ? 'flux' : 'slice'} />{/snippet}
    {#snippet sub()}
      {#if band.load.rate === null}{t('group.band.noFlow')}{:else}
        {#if band.load.partitions !== null}<span>{tn('group.band.loadOn', band.load.partitions)}</span>{/if}
        {#if live}<Deviation figure={usual} unit="rate" />{/if}
      {/if}
    {/snippet}
    {#snippet draw()}{#if hasCurve(readSerie)}<Spark cells={readSerie!.cells} from={readSerie!.from} step={readSerie!.step} w={48} h={28} fade testid="group-load-spark" />{/if}{/snippet}
  </BandTile>

  <!-- Entrant et sortant -->
  {#if band.flow}
    {@const fl = band.flow}
    <BandTile
      testid="group-tile-flow"
      niveau={level(fl.tone)}
      markTestid="group-mark-flow"
      value={fl.read === null ? '—' : t('group.band.read', { n: rateWords(fl.read) })}
      valueTestid="group-flow-read"
      subTitle={gapWords}
      href={href('produced')}
      goLabel={t('group.band.flow')}
      goTitle={t('group.sum.producedTip')}
      goTestid="group-go-flow">
      {#snippet label()}{t('group.band.flow')}{/snippet}
      {#snippet sub()}<span data-testid="group-summary-produced">{fl.produced === null ? '—' : t('group.band.produced', { n: rateWords(fl.produced) })}</span>{#if gapWords}<span>· {gapWords}</span>{/if}{/snippet}
      {#snippet draw()}
        <span class="stack">
          {#if hasCurve(producedSerie)}<Spark cells={producedSerie!.cells} from={producedSerie!.from} step={producedSerie!.step} w={48} h={28} fade testid="group-flow-spark" />{/if}
          <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
            <defs>{@render gradient('fa', '--series-1', true)}{@render gradient('fb', '--series-2', true)}</defs>
            <rect x="0" y="4" width="48" height="8" rx="4" fill="url(#{uid}-fa)" />
            {#if flowRatio !== null}
              <rect x="0" y="16" width={Math.max(4, 48 * flowRatio)} height="8" rx="4" fill="url(#{uid}-fb)" />
            {:else}
              <rect x="0.5" y="16.5" width="47" height="7" rx="3.5" fill="none" stroke="var(--border)" stroke-dasharray="3 3" />
            {/if}
          </svg>
        </span>
      {/snippet}
    </BandTile>
  {:else}
    <BandTile testid="group-tile-flow" markTestid="group-mark-flow" state="none" valueTestid="group-summary-produced">
      {#snippet label()}{t('group.band.flow')}{/snippet}
      {#snippet sub()}{t('group.band.noFlow')}{/snippet}
    </BandTile>
  {/if}

  <!-- Retard -->
  {#if lg}
    <BandTile
      testid="group-tile-lag"
      niveau={level(lg.tone)}
      markTestid="group-mark-lag"
      value={delayWords}
      valueTitle={delayWords}
      valueTestid="group-summary-delay"
      subTitle={[lagMessages, peakWords, catchWords, refWords].filter(Boolean).join(' · ')}
      href={href('delay')}
      goLabel={t('group.band.lag')}
      goTitle={t('group.sum.delayTip')}
      goTestid="group-go-lag"
      corner={live && pin && lg.seconds !== null ? lagPin : undefined}>
      {#snippet label()}{t('group.band.lag')}{/snippet}
      {#snippet sub()}
        <span data-testid="group-summary-lag">{lagMessages}</span>
        {#if peakWords}<span data-testid="group-lag-peak">· {peakWords}</span>{/if}
        {#if catchWords}<span data-testid="group-lag-catch">· {catchWords}</span>{/if}
        {#if refWords}<span data-testid="group-lag-ref">· {refWords}</span>{/if}
      {/snippet}
      {#snippet draw()}{#if hasCurve(lagSpark)}<Spark cells={lagSpark!.cells} from={lagSpark!.from} step={lagSpark!.step} w={48} h={28} fade testid="group-lag-spark" />{/if}{/snippet}
    </BandTile>
  {:else}
    <BandTile testid="group-tile-lag" markTestid="group-mark-lag" state="none" valueTestid="group-summary-delay" subTestid="group-summary-lag">
      {#snippet label()}{t('group.band.lag')}{/snippet}
      {#snippet sub()}{t('group.band.noReading')}{/snippet}
    </BandTile>
  {/if}

  <!-- Taille -->
  {#if band.size}
    {@const z = band.size}
    <BandTile
      testid="group-tile-size"
      niveau={level(z.tone)}
      markTestid="group-mark-size"
      value={z.margin.main || '—'}
      valueTitle={z.margin.note || undefined}
      rowTestid="group-size"
      subTitle={z.margin.note || z.margin.sub}
      href={href('lag')}
      goLabel={t('group.band.size')}
      goTitle={z.margin.note || undefined}
      goTestid="group-go-size">
      {#snippet label()}{t('group.band.size')}{/snippet}
      {#snippet sub()}{z.margin.sub}{#if z.atRisk > 0}<span title={tn('group.band.sizeAtRisk', z.atRisk)}>· {tn('group.band.sizeAtRisk', z.atRisk)}</span>{/if}{/snippet}
      {#snippet draw()}{#if hasCurve(sizeSpark)}<Spark cells={sizeSpark!.cells} from={sizeSpark!.from} step={sizeSpark!.step} w={48} h={28} fade testid="group-size-spark" />{/if}{/snippet}
    </BandTile>
  {:else}
    <BandTile testid="group-tile-size" markTestid="group-mark-size" state="none" subTitle={live ? undefined : t('group.band.sizePast')}>
      {#snippet label()}{t('group.band.size')}{/snippet}
      {#snippet sub()}{live ? t('group.band.sizeNone') : t('group.band.sizePast')}{/snippet}
      {#snippet draw()}{#if hasCurve(sizeSpark)}<Spark cells={sizeSpark!.cells} from={sizeSpark!.from} step={sizeSpark!.step} w={48} h={28} fade testid="group-size-spark" />{/if}{/snippet}
    </BandTile>
  {/if}

  <!-- Équilibre -->
  {#if bl}
    <BandTile
      testid="group-tile-balance"
      niveau={level(bl.tone)}
      markTestid="group-mark-balance"
      value={moving ? movingWords : balanceWord}
      valueTitle={moving ? movingWords : balanceWord}
      valueTestid="group-summary-balance"
      subTitle={(moving ? movingSub : balanceNumbers) || undefined}
      href={bl.code === 'not_applicable' ? undefined : href('balance')}
      goLabel={t('group.band.balance')}
      goTitle={t('group.sum.balanceTip')}
      goTestid="group-go-balance">
      {#snippet label()}{t('group.band.balance')}{/snippet}
      {#snippet sub()}{#if moving}<span title={movingSub}>{movingSub}</span>{:else}{balanceNumbers}{/if}{@render orphansLink()}{/snippet}
      {#snippet draw()}
        {#if eq}
          <svg width="58" height="34" viewBox="0 0 58 34" role="img" aria-label={t('group.target.balance.aria', { list: movingWords })} data-testid="group-balance-eq">
            <defs>
              {@render gradient('eqk', '--series-1')}
              <pattern id="{uid}-hw" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" fill="var(--warn)" opacity=".6" /></pattern>
            </defs>
            {#each eq.ms as m, i (m.id)}
              {@const x = 3 + i * eq.step}
              {@const hk = m.kept * eq.unit}
              {@const hg = m.give * eq.unit}
              {@const ha = m.await * eq.unit}
              {#if m.kept}<rect x={x} y={32 - hk} width={eq.w} height={hk} rx="1.5" fill="url(#{uid}-eqk)" /><path d="M{x} {32 - hk}h{eq.w}" stroke="var(--series-1)" stroke-width="1.6" />{/if}
              {#if m.give}<rect {x} y={32 - hk - hg} width={eq.w} height={hg} rx="1.5" fill="url(#{uid}-hw)" stroke="var(--warn)" stroke-width=".8" data-kind="give" />{/if}
              {#if m.await}<rect x={x + 0.5} y={32 - hk - hg - ha} width={eq.w - 1} height={ha} rx="1.5" fill="none" stroke="var(--series-3)" stroke-width="1.1" stroke-dasharray="2.5 1.8" data-kind="await" />{/if}
            {/each}
            {#if eq.aim !== null}<path d="M0 {eq.aim}H58" stroke="var(--muted)" stroke-width=".8" stroke-dasharray="1.5 2.5" />{/if}
          </svg>
        {:else}
        <span class="stack">
          {#if hasCurve(balanceSerie ?? undefined)}<Spark cells={balanceSerie!.cells} from={balanceSerie!.from} step={balanceSerie!.step} w={48} h={28} fade fmt={(n) => `× ${num(Math.round(n * 10) / 10)}`} testid="group-balance-spark" />{/if}
          {#if balanceRatio !== null}
            <svg width="48" height="28" viewBox="0 0 48 28" aria-hidden="true">
              <defs>{@render gradient('ba', '--series-1', true)}{@render gradient('bb', '--warn', true)}</defs>
              <rect x="0" y="4" width="48" height="8" rx="4" fill="url(#{uid}-ba)" />
              <rect x="0" y="16" width={Math.max(4, 48 * balanceRatio)} height="8" rx="4" fill="url(#{uid}-{bl.tone === 'warn' ? 'bb' : 'ba'})" />
            </svg>
          {/if}
        </span>
        {/if}
      {/snippet}
    </BandTile>
  {:else}
    <BandTile testid="group-tile-balance" markTestid="group-mark-balance" state="none" valueTestid="group-summary-balance">
      {#snippet label()}{t('group.band.balance')}{/snippet}
      {#snippet sub()}{t('group.band.noFlow')}{@render orphansLink()}{/snippet}
    </BandTile>
  {/if}
</BandRow>

<style>
  /* The curve over the ratio bar: two drawings in the 48 × 28 place. */
  .stack {
    display: grid;
    grid-template-rows: 14px 14px;
    width: 48px;
    height: 28px;
  }
  .stack :global(svg) {
    height: 14px;
  }
  /* The sub-link of the orphans stays above the stretched link of the tile. */
  .orphans {
    position: relative;
    z-index: 1;
    text-decoration: none;
  }
</style>
