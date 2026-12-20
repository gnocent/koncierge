<script lang="ts">
  // The tile of a cluster in the "Control" view of the home screen: its problems by level as a ring (counts, no score), its inventory,
  // its rates over 24 h, its storage and its companions. The sections sit on the rows of the grid of the page (subgrid), so that the
  // tiles side by side line up. Without its block (still loading) the tile keeps its size, with placeholders.
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import Spark from '../Spark.svelte';
  import Ecosystem from './Ecosystem.svelte';
  import FleetLines from './FleetLines.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { clusterLevel, isUnseen } from '../../lib/fleet';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { brokerGrid, ringArcsWithUpcoming } from '../../lib/fleetRing';
  import { ageText, configLine, ICONS_MAX } from '../../lib/checks';
  import { bytes, dateTime, duration, num, rate, timeOfDay } from '../../lib/format';
  import { failureLabel } from '../../lib/issues';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';

  let { item: c, block }: { item: FleetItem; block?: FleetBlock } = $props();

  const s = $derived(c.summary);
  const env = $derived(c.environment || 'none');
  const seen = $derived(c.state === 'ok');
  const down = $derived(isUnseen(c));
  // What is shown of a cluster that does not answer is its last capture, dimmed.
  const old = $derived(!seen);
  // The pass that makes the memo fails: what is shown is the state of its date, not of now, and has no colour to mislead.
  const memoStale = $derived(!!c.failing_since && c.state !== 'failed');
  const ringOld = $derived(old || memoStale);
  const open = $derived(fleetView.opened === c.id);
  const toggle = () => router.set({ cluster: open ? null : c.id });
  const arcs = $derived(ringArcsWithUpcoming(c.counts));
  // What is to treat: the high and medium points; a low one (info) is said in the legend, never counted nor coloured.
  const todo = $derived(c.counts.severe + c.counts.warn);
  const grid = $derived(brokerGrid(c.totals.brokers, s.racks ?? 1));
  const hw = $derived(s.racks ? tn('fleet.ctl.hw', s.racks, { b: tn('fleet.brokers', c.totals.brokers) }) : tn('fleet.brokers', c.totals.brokers));
  const quiet = $derived(c.counts.severe + c.counts.warn + c.counts.upcoming === 0);
  const levels = ['severe', 'warn', 'info', 'upcoming'] as const;
  const hatch = $derived(`hatch-${c.id.replace(/\W/g, '_')}`);
  // One light gradient per level of the ring, its identifier unique to the tile.
  const grad = (level: string) => `ringg-${level}-${c.id.replace(/\W/g, '_')}`;
  const RING_INK: Record<string, string> = { severe: 'var(--bad)', warn: 'var(--warn)', info: 'var(--accent)' };
  const R = 31;
  const C = 2 * Math.PI * R;
  const fill = $derived(s.storage && s.storage.total > 0 ? (s.storage.used / s.storage.total) * 100 : undefined);
  const hasBlock = $derived(!!block);
  // The clock of the screen, for « Collecté il y a 25 s » (ticks every 5 s), as on the Summary tile.
  let nowMs = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (nowMs = Date.now()), 5000);
    return () => clearInterval(id);
  });
  const ago = $derived(c.last_contact ? t('fleet.syn.ago', { d: duration(Math.max(0, nowMs - c.last_contact)) }) : '');
  // The 48 points of 30 min end now: the series start 24 h before the last of them.
  const from = $derived(Math.round(nowMs / 1000) - 48 * 1800);
  // The line « Configuration »: the counts of the morning check, asked for once for the whole page (fleetView.morning).
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tn(k as never, n, v) };
  const morning = $derived(fleetView.morning?.clusters.find((x) => x.id === c.id));
  const cfg = $derived(fleetView.morning && morning ? configLine(morning, fleetView.morning.at) : null);
  const cfgState = $derived(fleetView.morningFailed ? 'failed' : !fleetView.morning ? 'loading' : !cfg || cfg.unread ? 'unread' : cfg.rows.length > 0 ? 'findings' : cfg.clear ? 'clear' : 'unjudged');
  const CFG_PICTO = { severe: 'critical', warn: 'caution', info: 'annotation' } as const;
  const topRate = $derived(Math.max(0, ...(block?.rates?.produced ?? []).map((v) => v ?? 0), ...(block?.rates?.read ?? []).map((v) => v ?? 0)));
</script>

<!-- A click on the tile, outside its links and its buttons, opens its detail as the line does. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="tile" class:open class:down class:unseen={isUnseen(c)} data-testid="fleet-ctl-tile" data-cluster={c.id} data-state={c.state} data-level={clusterLevel(c).niveau} data-env={env} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && toggle()}>
  <section class="s-head">
    <span class="ico" class:old data-testid="fleet-ctl-picto-brokers" title={tn('fleet.brokers', c.totals.brokers)}>
      <svg viewBox="0 0 48 48" width="54" height="54" aria-hidden="true">
        {#each grid.racks as r}
          <rect x={r.x} y="3" width={r.w} height="42" rx="2.2" class="rack" />
          {#each r.cells as k}
            <rect x={k.x} y={k.y} width={k.w} height={k.h} rx="1.2" class="cell" />
            <circle cx={k.x + k.w - 2.2} cy={k.y + k.h / 2} r="1.1" class="led" />
          {/each}
        {/each}
      </svg>
    </span>
    <div class="who">
      <button type="button" class="name" aria-expanded={open} onclick={toggle} data-testid="fleet-ctl-name">{c.name}</button>
      {#if c.id !== c.name || block?.summary.version}
        <div class="idl">
          {#if c.id !== c.name}<span class="id mono muted" data-testid="fleet-ctl-id">{c.id}</span>{/if}
          {#if block?.summary.version}<span class="muted" data-testid="fleet-ctl-version">{t('fleet.version', { v: block.summary.version })}</span>{/if}
        </div>
      {/if}
      <div class="tags">
        <span class="tag" data-testid="fleet-ctl-env"><i class="d"></i>{t(`home.environment.${env}` as Key)}</span>
        {#if c.sim}<span class="tag sim">{t('home.sim')}</span>{/if}
        {#if !clusters.byId(c.id)?.actions}<span class="tag" data-testid="fleet-ctl-readonly">{t('cluster.readonly')}</span>{/if}
        {#if memoStale}<span class="tag memo-stale" data-testid="fleet-ctl-memo-stale"><CurveIcon name="hourglass" size={12} testid="fleet-ctl-memo-stale-picto" /> {t('fleet.memoStale', { at: dateTime(c.memo_at) })}</span>{/if}
        {#if c.partial}<span class="tag" data-testid="fleet-ctl-partial">{t('fleet.partial')}</span>{/if}
        {#if c.state === 'failed' || c.state === 'reading'}<span class="tag" data-testid="fleet-ctl-state">{t(`fleet.state.${c.state}` as Key)}</span>{/if}
      </div>
      <div class="hw muted" data-testid="fleet-ctl-hw">{hw}</div>
    </div>
  </section>

  <section class="s-state">
    {#if down}
      <div class="cause" data-testid="fleet-ctl-cause">
        <CurveIcon name="caution" size={26} testid="fleet-ctl-cause-picto" />
        <div>
          <b>{t(`fleet.state.${c.state}` as Key)}</b>
          <span class="muted">{t(`fleet.cause.${c.state}` as Key)} {c.error ? failureLabel(c.error) : ''}</span>
          <span class="muted">{#if c.state === 'unreachable' && c.last_contact}{t('fleet.lastContact', { at: dateTime(c.last_contact) })}{/if} {#if c.attempt_at}{t('fleet.lastAttempt', { at: dateTime(c.attempt_at) })}{/if}</span>
          {#if c.totals.brokers}<span class="muted" data-testid="fleet-ctl-stale"><CurveIcon name="hourglass" size={12} testid="fleet-ctl-stale-picto" /> {t('fleet.stale', { at: dateTime(c.last_contact) })}</span>{/if}
        </div>
      </div>
    {:else if c.state === 'failed'}
      <div class="cause" data-testid="fleet-ctl-cause"><span class="muted">{t('fleet.cause.failed')}</span></div>
    {:else if c.state === 'reading'}
      <!-- A first reading in progress: the counts are at zero because nothing was read yet, not because there is nothing to report. -->
      <div class="cause"><span class="muted">{t('fleet.state.reading')}</span></div>
    {:else}
      <svg class="ring" class:old={ringOld} viewBox="0 0 80 80" width="92" height="92" role="img" aria-label={t('fleet.ctl.ring')} data-testid="fleet-ctl-ring" data-quiet={quiet ? '' : undefined}>
        <defs><pattern id={hatch} patternUnits="userSpaceOnUse" width="4" height="4" patternTransform="rotate(45)"><rect width="2" height="4" class="hatch" /></pattern>
          {#each Object.entries(RING_INK) as [lv, ink] (lv)}
            <linearGradient id={grad(lv)} x1="0" y1="0" x2="1" y2="1"><stop offset="0" style:stop-color={`color-mix(in srgb, ${ink} 68%, var(--glass-hi))`} /><stop offset="1" style:stop-color={ink} /></linearGradient>
          {/each}
        </defs>
        <circle cx="40" cy="40" r={R} fill="none" stroke-width="10" class="track" />
        {#each arcs as a (a.level)}
          <circle cx="40" cy="40" r={R} fill="none" stroke-width="10" class={`arc ${a.level}`} stroke={a.level === 'upcoming' ? `url(#${hatch})` : `url(#${grad(a.level)})`} stroke-dasharray={`${Math.max(0, a.len * C - 2)} ${C}`} stroke-dashoffset={-a.start * C} transform="rotate(-90 40 40)" data-testid={`fleet-ctl-arc-${a.level}`} data-n={a.n} />
        {/each}
        {#if quiet}
          <path d="M30 41l7 7 14-15" fill="none" class="check" stroke-width="4" stroke-linecap="round" stroke-linejoin="round" />
        {:else}
          <text x="40" y="43" text-anchor="middle" class="big" data-testid="fleet-ctl-total">{todo}</text>
          <text x="40" y="55" text-anchor="middle" class="small">{tn('fleet.ctl.problems', todo)}</text>
        {/if}
      </svg>
      {#if quiet}
        <div class="calm" class:old={ringOld} data-testid="fleet-ctl-none"><b>{t('fleet.ctl.none')}</b><span class="muted">{t('fleet.ctl.noneSub')}</span></div>
      {:else}
        <ul class="legend" class:old={ringOld} data-testid="fleet-ctl-legend">
          {#each levels as l (l)}
            {@const n = c.counts[l]}
            <li class:zero={n === 0} data-level={l} data-n={n} data-testid={`fleet-ctl-level-${l}`}><i class="sw {l}"></i><b>{n}</b><span>{tn(`fleet.pill.${l}` as PluralKey, n).replace(/^\d+\s*/, '')}</span></li>
          {/each}
        </ul>
      {/if}
    {/if}
  </section>

  <section class="inv" class:old data-testid="fleet-ctl-inventory">
    <div title={tn('unit.topics', c.totals.topics)}><span><CurveIcon name="cylinder" size={20} testid="fleet-ctl-picto-topics" /><b>{num(c.totals.topics)}</b></span>{t('fleet.ctl.topics')}</div>
    <div title={tn('unit.partitions', c.totals.partitions)}><span><CurveIcon name="queue" size={20} testid="fleet-ctl-picto-partitions" /><b>{num(c.totals.partitions)}{#if s.replication}<small> × {num(s.replication)}</small>{/if}</b></span>{t('fleet.ctl.partitions')}</div>
    <div title={tn('fleet.groups', c.totals.groups)}><span><CurveIcon name="people" size={20} testid="fleet-ctl-picto-groups" /><b>{num(c.totals.groups)}</b></span>{t('fleet.ctl.groupsLong')}</div>
  </section>

  <section class="rates" class:old data-testid="fleet-ctl-rates">
    {#each [{ k: 'produced', label: 'fleet.fig.produced', v: s.produce, series: block?.rates?.produced, color: 'var(--accent)' }, { k: 'read', label: 'fleet.fig.read', v: s.read, series: block?.rates?.read, color: 'var(--accent-2)' }] as r (r.k)}
      <div class="met" data-testid={`fleet-ctl-rate-${r.k}`}>
        <span class="k">{t(r.label as Key)}</span>
        <span class="curve" style:--series-1={r.color}>
          {#if r.series}<Spark fade cells={r.series} {from} step={1800} max={topRate} w={132} h={30} fmt={rate} testid={`fleet-ctl-spark-${r.k}`} />{:else}<span class="ph" class:wait={!hasBlock}></span>{/if}
        </span>
        <span class="v">{r.v !== undefined ? rate(r.v) : '—'} <small>msg/s</small></span>
      </div>
    {/each}
  </section>

  <section class="store" class:old data-testid="fleet-ctl-storage">
    <div class="met">
      <span class="k">{t('fleet.fig.storage')}</span>
      <span class="gauge" class:warn={fill !== undefined && fill >= 85} class:bad={fill !== undefined && fill >= 95} role="img" aria-label={fill !== undefined ? `${Math.round(fill)} %` : '—'} data-part={fill !== undefined ? Math.round(fill) : undefined}><i style:width={`${Math.max(fill ?? 0, fill ? 1.5 : 0)}%`}></i><u></u></span>
      <span class="v" class:bad-ink={fill !== undefined && fill >= 95}>{fill !== undefined ? `${fill < 1 ? '< 1' : Math.floor(fill)} %` : '—'}</span>
    </div>
    <div class="met sub"><span></span><span class="muted">{s.storage ? t('fleet.ctl.storageOf', { used: bytes(s.storage.used), total: bytes(s.storage.total) }) : ''}</span></div>
  </section>

  <section class="eco" class:old>
    {#if seen}<Ecosystem {c} {s} compact />{/if}
    {#if block}<FleetLines {c} body={block} notes />{:else}<span class="ph wait wide"></span>{/if}
  </section>

  <section class="cfg" data-testid="fleet-ctl-config" data-state={cfgState} data-stale={cfg?.stale ? '' : undefined}>
    <a class="cfgl" href={href(`/c/${enc(c.id)}/checks`)} data-testid="fleet-ctl-config-link">
      <span class="k">{t('checks.home.title')}</span>
      {#if cfgState === 'failed' || cfgState === 'unread'}
        <span class="muted" data-testid="fleet-ctl-config-none">{t(cfgState === 'failed' ? 'checks.home.notRead' : 'checks.home.unread')}</span>
      {:else if cfgState === 'loading' || !cfg}
        <span class="ph wait wide"></span>
      {:else}
        {#if cfg.rows.length > 0}
          <span class="levels" class:hatched={cfg.stale}>
            {#each cfg.rows as r (r.level)}
              <span class="lv" data-testid={`fleet-ctl-config-${r.level}`} data-n={r.count} data-mode={r.mode} title={tn(`checks.tile.count`, r.count) + ' · ' + t(`checks.level.${r.level}` as Key)}>
                {#if r.mode === 'icons'}
                  {#each Array.from({ length: Math.min(r.count, ICONS_MAX) }) as _, i (i)}<CurveIcon name={CFG_PICTO[r.level]} size={15} testid="fleet-ctl-config-icon" />{/each}
                {:else}
                  <CurveIcon name={CFG_PICTO[r.level]} size={15} testid="fleet-ctl-config-icon" />
                {/if}
                <!-- The count is said in words too: a lone pictogram does not say what it counts. -->
                <b>{r.count}</b> <span class="muted">{t(`checks.level.${r.level}` as Key)}</span>
              </span>
            {/each}
          </span>
        {:else if cfg.clear}
          <span class="clear" data-testid="fleet-ctl-config-clear"><b>{t('checks.home.clear')}</b> <span class="muted">{t('checks.home.clearText')}</span></span>
        {/if}
        {#if cfg.unjudged > 0}<span class="muted" data-testid="fleet-ctl-config-unjudged">{tn('checks.home.unjudged', cfg.unjudged)}</span>{/if}
        <span class="muted" data-testid="fleet-ctl-config-age">{cfg.stale ? t('checks.home.stale', { age: ageText(cfg.ageMs, tr) }) : t('checks.reading', { time: timeOfDay(morning!.config!.at) })}</span>
      {/if}
    </a>
  </section>

  <section class="foot">
    <span class="cdot" class:bad={old}></span>
    <span class="when muted" data-testid="fleet-ctl-when" title={c.last_contact ? dateTime(c.last_contact) : undefined}>{#if c.last_contact}{old ? t('fleet.lastContact', { at: dateTime(c.last_contact) }) : t('fleet.ctl.collected', { at: ago })}{/if}</span>
    {#if c.state !== 'unreachable' && c.state !== 'never'}
      <a class="btn enter" href={href(`/c/${enc(c.id)}`)} data-testid="fleet-ctl-enter">{t('fleet.enter')}</a>
    {:else}
      <a href={href(`/c/${enc(c.id)}`)} data-testid="fleet-ctl-open">{t('fleet.openAnyway')}</a>
    {/if}
  </section>
</article>

<style>
  .tile {
    --hue: var(--border-strong);
    --up: color-mix(in srgb, var(--accent) 50%, #c23fe0);
    grid-row: span 8;
    display: grid;
    grid-template-rows: subgrid;
    row-gap: 0;
    position: relative;
    min-width: 0;
    overflow: hidden;
    background: linear-gradient(180deg, var(--glass-hi), var(--glass));
    backdrop-filter: blur(14px) saturate(1.3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow-tile, inset 0 1px 0 var(--hairline));
    cursor: pointer;
    transition:
      transform var(--fast) var(--ease),
      border-color var(--fast) var(--ease);
  }
  .tile[data-env='production'] {
    --hue: var(--accent);
  }
  .tile[data-env='preproduction'],
  .tile[data-env='qualification'] {
    --hue: var(--accent-2);
  }
  .tile[data-env='backup'] {
    --hue: var(--up);
  }
  .tile[data-env='integration'],
  .tile[data-env='development'] {
    --hue: var(--ok);
  }
  .tile::before {
    content: '';
    position: absolute;
    inset: 0 0 auto 0;
    height: 3px;
    background: var(--hue);
    z-index: 1;
  }
  .tile.down::before {
    background: repeating-linear-gradient(90deg, var(--bad) 0 8px, color-mix(in srgb, var(--bad) 40%, transparent) 8px 12px);
  }
  .tile:hover {
    transform: translateY(-2px);
    border-color: var(--accent);
    box-shadow: 0 12px 30px color-mix(in srgb, var(--accent) 14%, transparent);
  }
  .tile.open {
    border-color: var(--accent);
  }
  .tile.unseen {
    border-style: dashed;
  }
  .tile.down {
    border-color: color-mix(in srgb, var(--bad) 40%, var(--border));
  }
  .tile > section {
    padding: var(--s2) var(--s4);
    min-width: 0;
  }
  .tile > section + section {
    border-top: 1px solid var(--border);
  }
  .s-head {
    display: flex;
    gap: var(--s3);
    align-items: flex-start;
    padding-top: var(--s4) !important;
  }
  .ico {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .ico .rack {
    fill: var(--accent-soft);
    stroke: var(--border-strong);
    stroke-width: 1.1;
  }
  .ico .cell {
    fill: var(--hue);
  }
  .ico .led {
    fill: #5ee0a0;
  }
  .ico.old .cell {
    fill: var(--muted);
  }
  .ico.old .led {
    fill: var(--bad);
  }
  .who {
    min-width: 0;
    flex: 1;
  }
  /* The name wraps on as many lines as it needs: never cut. */
  .name {
    all: unset;
    display: block;
    cursor: pointer;
    font-weight: 600;
    font-size: var(--t3);
    line-height: 1.25;
    overflow-wrap: anywhere;
    color: var(--text);
  }
  .hw {
    font-size: var(--t1);
    margin-top: var(--s1);
  }
  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .tag {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    background: var(--panel);
    color: var(--muted);
    white-space: nowrap;
  }
  .tag .d {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--hue);
  }
  [data-env='production'] [data-testid='fleet-ctl-env'] {
    color: var(--text);
    font-weight: 600;
  }
  .memo-stale {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .idl {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: baseline;
    font-size: var(--t1);
  }
  .id {
    overflow-wrap: anywhere;
  }
  .tag.sim {
    border-style: dashed;
  }
  .s-state {
    display: flex;
    align-items: center;
    gap: var(--s4);
  }
  .ring {
    flex: none;
  }
  .ring .track {
    stroke: var(--well);
  }
  /* The colour of the ring and of the tile is the level the server served for the cluster; without one it stays neutral. */
  .tile[data-level='ok'] .ring .track {
    stroke: color-mix(in srgb, var(--ok) 40%, transparent);
  }
  .tile[data-level='warn'] .ring .track {
    stroke: color-mix(in srgb, var(--warn) 30%, var(--well));
  }
  .tile[data-level='bad'] .ring .track {
    stroke: color-mix(in srgb, var(--bad) 30%, var(--well));
  }
  .tile[data-level='warn'] {
    border-color: color-mix(in srgb, var(--warn) 45%, var(--border));
  }
  .tile[data-level='bad'] {
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }
  .ring .check {
    stroke: var(--muted);
  }
  .tile[data-level='ok'] .ring .check {
    stroke: var(--ok);
  }
  .ring .big {
    font-size: var(--t5);
    font-weight: 600;
    fill: var(--text);
  }
  .ring .small {
    font-size: var(--t1);
    transform: scale(0.72);
    transform-origin: 40px 55px;
    fill: var(--muted);
  }
  .ring .hatch {
    fill: var(--up);
  }
  .old {
    opacity: 0.5;
    filter: grayscale(0.6);
  }
  .legend {
    list-style: none;
    margin: 0;
    padding: 0;
    flex: 1;
    min-width: 0;
    display: grid;
    grid-template-columns: auto auto 1fr;
    gap: var(--s1) var(--s2);
    align-items: center;
    font-size: var(--t2);
  }
  .legend li {
    display: contents;
  }
  .legend b {
    text-align: right;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .legend .zero {
    opacity: 0.5;
  }
  .legend .zero b {
    font-weight: 500;
  }
  .sw {
    width: 10px;
    height: 10px;
    border-radius: var(--r1);
    background: var(--border-strong);
  }
  .sw.severe {
    background: var(--bad);
  }
  .sw.warn {
    background: var(--warn);
  }
  .sw.info {
    background: var(--accent);
  }
  .sw.upcoming {
    background: repeating-linear-gradient(135deg, transparent 0 2px, var(--up) 2px 3.5px);
    box-shadow: inset 0 0 0 1px var(--up);
  }
  .calm {
    display: flex;
    flex-direction: column;
    font-size: var(--t2);
  }
  .calm b {
    color: var(--ok-ink);
  }
  .cause {
    display: flex;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .cause > div {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .cause b {
    color: var(--bad-ink);
  }
  .inv {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--s1) var(--s2);
    align-content: center;
  }
  .inv > div {
    display: flex;
    flex-direction: column;
    gap: 0;
    min-width: 0;
    font-size: var(--t1);
    color: var(--muted);
    line-height: 1.2;
  }
  .inv > div > span {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .inv b {
    color: var(--text);
    font-size: var(--t3);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .inv small {
    color: var(--muted);
    font-weight: 500;
    font-size: var(--t1);
  }
  .met {
    display: grid;
    grid-template-columns: 4rem minmax(0, 1fr) auto;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .met + .met {
    margin-top: var(--s1);
  }
  .k {
    color: var(--muted);
  }
  .v {
    font-weight: 600;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .v small {
    color: var(--muted);
    font-weight: 400;
  }
  .v.bad-ink {
    color: var(--bad-ink);
  }
  .rates {
    display: flex;
    flex-direction: column;
    justify-content: center;
  }
  .curve {
    min-width: 0;
    overflow: hidden;
  }
  .ph {
    display: block;
    height: 26px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .ph.wait {
    opacity: 0.5;
  }
  .ph.wide {
    height: 14px;
    margin-top: var(--s1);
  }
  .gauge {
    position: relative;
    display: block;
    height: 8px;
    border-radius: var(--r1);
    background: var(--well);
    box-shadow: inset 0 0 0 1px var(--border);
    overflow: hidden;
  }
  .gauge i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: linear-gradient(90deg, var(--accent), var(--accent-2));
  }
  .gauge.warn i {
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 62%, var(--glass-hi)), var(--warn));
  }
  .gauge.bad i {
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 62%, var(--glass-hi)), var(--bad));
  }
  /* The mark of the limit at 85 %. */
  .gauge u {
    position: absolute;
    left: 85%;
    top: 0;
    bottom: 0;
    width: 1px;
    background: var(--border-strong);
  }
  .store {
    display: flex;
    flex-direction: column;
    justify-content: center;
  }
  .sub {
    font-size: var(--t1);
    margin-top: var(--s1);
  }
  .eco {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    justify-content: center;
  }
  /* The two companions as pastilles, dotted when not configured. */
  .eco :global(.eco) {
    gap: var(--s2);
  }
  .eco :global(.ep[data-tone='none']) {
    background: none;
    border-style: dashed;
    border-color: var(--border-strong);
  }
  .cfgl {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    color: inherit;
    font-size: var(--t1);
  }
  .cfgl:hover {
    text-decoration: none;
  }
  .cfgl:hover .k {
    color: var(--accent);
  }
  .levels {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s1);
    border-radius: var(--r1);
  }
  .lv {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
  }
  .lv b {
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  /* The counts of an old reading: hatched and dimmed, so that they do not pass for the state of now. */
  .levels.hatched {
    background: var(--mute-hatch);
  }
  .levels.hatched .lv {
    opacity: 0.55;
  }
  .clear b {
    color: var(--ok-ink);
  }
  .foot {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .cdot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--ok);
    flex: none;
  }
  .cdot.bad {
    background: var(--bad);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--bad) 20%, transparent);
  }
  .when {
    flex: 1;
    min-width: 0;
  }
  .foot .enter:hover {
    text-decoration: none;
    filter: brightness(1.1);
  }
  .enter {
    display: inline-flex;
    align-items: center;
    height: 28px;
    padding: 0 var(--s3);
    border-radius: var(--r1);
    flex: none;
    white-space: nowrap;
    background: linear-gradient(120deg, color-mix(in srgb, var(--accent) 72%, #1b2370), color-mix(in srgb, var(--accent) 60%, #0b1250));
    color: #fff;
    border-color: transparent;
    font-weight: 500;
    box-shadow: 0 2px 6px color-mix(in srgb, var(--accent) 30%, transparent);
  }
</style>
