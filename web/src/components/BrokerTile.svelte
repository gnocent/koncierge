<script module lang="ts">
  /** The three drawings of a broker: a full card, a compact one (17 to 64 brokers), a cell (more than 64). */
  export type TileSize = 'full' | 'compact' | 'dense';
</script>

<script lang="ts">
  // One broker on the map, as a card of health. Full (up to 16 brokers): its number, the half-dial of its disk, and the
  // bars of its replicas, of what it takes in and of what it sends out, on the scale of the busiest broker with a tick at
  // the mean of the cluster. Compact (17 to 64): the number and four micro-bars, the values in the tooltip. Dense (more
  // than 64): the four micro-bars alone, a cell. The bars move by transform: a change of reading slides the segments,
  // nothing reflows. A hot point (a figure of 1.5 times the mean, a disk of 85 %) is flagged by a triangle and an amber edge.
  import type { MapBroker } from '../lib/api';
  import { LOAD_THRESHOLDS, type BrokerFigures, type Health, type HotKind } from '../lib/brokerHealth.svelte';
  import { bytes, num, pct, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { clusters } from '../lib/clusters.svelte';
  import { brokerDisk, level, type Level } from '../lib/limits';
  import { tip } from '../lib/tip';
  import { fill as layerFill, type Layer } from '../lib/physique/layers';
  import { bytesPerSecond, usualLine } from '../lib/volume';
  import { lamesFor } from '../lib/physique/lames.svelte';
  import { levelOf } from '../lib/level';
  import CurveIcon from './CurveIcon.svelte';
  import Spark from './Spark.svelte';
  import Icon from './Icon.svelte';

  let {
    broker: b,
    max,
    href,
    size = 'full',
    health = null,
    offlineSince,
    lit = false,
    dim = false,
    simLost = false,
    pulse = 0,
    layer,
    curve,
    onsim,
    onopen,
    open = false,
  }: {
    broker: MapBroker;
    /** The replicas of the fullest broker: the scale of the bar of the replicas. */
    max: number;
    href: string;
    size?: TileSize;
    /** The figures of every broker, their means and maxima; null until the map is read. */
    health?: Health | null;
    /** When the problem that holds the broker offline began (ms). */
    offlineSince?: number;
    lit?: boolean;
    dim?: boolean;
    simLost?: boolean;
    /** 1 or 2 alternating while the figures change, 0 otherwise: the name of the keyframes restarts the single pulse. */
    pulse?: number;
    /** The layer of the map (a9): a mark under the figures, long as the value of the broker is on the scale of the layer, with the mean of the cluster as a tick. Absent: the tile of the v33. */
    layer?: Layer;
    /** The view of the mini-curve (a11): the cluster, the date and the window. The curve is read, with those of the other blades on screen, only while this tile is on screen; absent: no curve, no read (the tile of the v33). */
    curve?: { cluster: string; at?: number; win?: string | null };
    /** Absent from a dense cell, which has no bolt: the loss of a broker is simulated from its page. */
    onsim?: () => void;
    /** The home (a14): a plain click opens the card of the broker in the column instead of its screen; the link stays for a click with a key or the middle button. Absent: the link goes to the screen (the previews of a gesture). */
    onopen?: () => void;
    /** Its card is the one open in the column. */
    open?: boolean;
  } = $props();

  // The mini-curve: the tile says when it is on screen, the reader of the view gathers the blades that are and reads them once.
  const lames = $derived(curve ? lamesFor(curve.cluster, curve.at, curve.win) : null);
  let root = $state<HTMLElement>();
  $effect(() => {
    if (!lames || !root) return;
    const [l, id] = [lames, b.id];
    if (typeof IntersectionObserver === 'undefined') {
      l.show(id);
      return () => l.hide(id);
    }
    const io = new IntersectionObserver((es) => es.forEach((e) => (e.isIntersecting ? l.show(id) : l.hide(id))));
    io.observe(root);
    return () => {
      io.disconnect();
      l.hide(id);
    };
  });
  const cells = $derived(lames?.curves.get(b.id) ?? null);

  const dense = $derived(size === 'dense');
  const full = $derived(size === 'full');
  const share = (n: number) => (max > 0 ? Math.min(1, n / max) : 0);
  const leaders = $derived(share(b.leaders));
  const followers = $derived(share(b.followers));
  const out = $derived(share(b.out_of_isr));
  const adding = $derived(share(b.adding));
  const used = $derived(b.disk_total > 0 ? 1 - b.disk_usable / b.disk_total : null);
  // Isolated: out of the metadata, but it answers and runs. It is lost to the layout (`lost` is true), and looks
  // like what it is: a broker that runs and leads nothing, not one that is gone.
  const isolated = $derived(!!b.fenced);
  const gone = $derived(b.lost && !isolated);
  // Set aside by the collection: the figures are the last it heard.
  const stale = $derived(!!b.stale_since && !b.lost);
  // A broker that is not answering has no gauge to read: "—" in the place of each.
  const idle = $derived(gone || simLost);
  const disk = $derived(brokerDisk(clusters.diskTarget()));
  // The level of the broker, as the server judged it on its own facts: the frame follows it; the dials keep the color of their measure.
  const lv = $derived(levelOf(b).niveau);
  const fill = $derived(used === null ? '' : level(used, disk));
  const f = $derived<BrokerFigures | undefined>(health?.figures.get(b.id));
  const hot = $derived<HotKind[]>(idle ? [] : (f?.hot ?? []));
  const isHot = (...k: HotKind[]) => k.some((x) => hot.includes(x));
  const hotNames = $derived(hot.map((k) => t(`tile.hotKind.${k}` as Key)).join(', '));

  const mean = (n: number | null | undefined) => (n === null || n === undefined ? '—' : num(Math.round(n)));
  const rateText = (n: number | null | undefined) => (n === null || n === undefined ? '—' : bytesPerSecond(n));
  const roles = $derived(`${tn('tile.leaders', b.leaders)} · ${tn('tile.followers', b.followers)}`);

  // The bars of the throughput: what `/brokers` said (live only), on the scale of the busiest broker.
  interface Bar {
    /** 0 to 1; null: no bar, a dash. */
    share: number | null;
    tick: number | null;
    text: string;
    estimated: boolean;
    tip: string;
  }
  const ratio = (n: number, top: number | null | undefined) => (!top || top <= 0 ? 0 : Math.min(1, n / top));
  const tickOf = (m: number | null | undefined, top: number | null | undefined) => (m === null || m === undefined || !top || top <= 0 ? null : Math.min(1, m / top));
  const produced = $derived.by((): Bar => {
    if (!f || f.produced === null) {
      // `/brokers` is live only: at a date in the past there is nothing to say; live, it has not answered yet (or failed).
      return { share: null, tick: null, text: '—', estimated: false, tip: !health?.live ? t('tile.tip.past', { name: t('tile.g.produced') }) : !f || f.source === undefined ? t('tile.tip.notRead', { name: t('tile.g.produced') }) : t('vol.tip.unknown') };
    }
    const m = health?.mean.produced;
    return {
      share: ratio(f.produced, health?.max.produced),
      tick: tickOf(m, health?.max.produced),
      text: `${f.producedEstimated ? '≈ ' : ''}${rateText(f.produced)}`,
      estimated: f.producedEstimated,
      tip: [t(f.producedEstimated ? 'tile.tip.producedEst' : 'tile.tip.produced', { id: b.id, mean: rateText(m) }), f.producedEstimated ? '' : usualLine(f.usualIn)].filter(Boolean).join('\n'),
    };
  });
  const read = $derived.by((): Bar => {
    if (!f || f.read === null) {
      // Nothing is written for it: at a past date, an agent that stopped, a broker whose consumers may read from a replica of their rack
      // (the read is not given to the leader then, it would be wrong), or not read yet.
      const why =
        f?.source === 'agent_down'
          ? t('tile.tip.readMute', { id: b.id, since: f.since ? timeOfDay(f.since) : '—' })
          : f && f.produced !== null
            ? t('tile.tip.readRack', { id: b.id })
            : !health?.live
              ? t('tile.tip.past', { name: t('tile.g.read') })
              : t('tile.tip.notRead', { name: t('tile.g.read') });
      return { share: null, tick: null, text: '—', estimated: false, tip: why };
    }
    const m = health?.mean.read;
    return {
      share: ratio(f.read, health?.max.read),
      tick: tickOf(m, health?.max.read),
      text: `${f.readEstimated ? '≈ ' : ''}${rateText(f.read)}`,
      estimated: f.readEstimated,
      tip: [t(f.readEstimated ? 'tile.tip.readEst' : 'tile.tip.read', { id: b.id, mean: rateText(m) }), f.readEstimated ? '' : usualLine(f.usualOut)].filter(Boolean).join('\n'),
    };
  });
  const replicasTick = $derived(health && max > 0 ? Math.min(1, health.mean.replicas / max) : null);
  const replicasTip = $derived(
    t('tile.tip.replicas', { id: b.id, leaders: num(b.leaders), followers: num(b.followers), total: num(b.replicas), mean: mean(health?.mean.replicas), meanLeaders: mean(health?.mean.leaders) }),
  );
  const diskTip = $derived(
    used === null
      ? t('tile.diskUnknown')
      : t('tile.tip.disk', { id: b.id, pct: pct(used * 100), total: bytes(b.disk_total), used: bytes(b.disk_total - b.disk_usable), warn: pct(disk.warn * 100), bad: pct(disk.bad * 100) }),
  );
  // The layer of the map: the 12 figures of the tile stay (the principal ones drawn, the others in the tooltip); the layer adds its own mark.
  const layerValue = $derived(layer && !layer.off && !idle ? (layer.values.get(b.id) ?? null) : null);
  const layerMean = $derived.by(() => {
    if (!layer || layer.off) return null;
    const known = [...layer.values.values()].filter((v): v is number => v !== null);
    return known.length ? Math.min(1, known.reduce((a, v) => a + v, 0) / known.length / layer.scale) : null;
  });
  const layerFormat = (v: number) => (!layer ? '' : layer.unit === 'bytes_per_s' ? rateText(v) : layer.unit === 'share' ? pct(v * 100) : layer.unit === 'requests_per_s' ? t('phys.layer.requests.unit', { n: num(Math.round(v)) }) : num(Math.round(v)));
  const layerText = $derived(layerValue === null ? '—' : `${layer?.approx ? '≈ ' : ''}${layerFormat(layerValue)}`);
  const layerTip = $derived(
    !layer
      ? ''
      : [
          t(layer.label as Key),
          layer.off ? t((layer.offReason ?? 'phys.layer.off.no_data') as Key) : `${t('phys.layer.value', { id: b.id, value: layerText })}${layerMean === null || !layer.scale ? '' : ` · ${t('phys.layer.mean', { mean: `${layer.approx ? '≈ ' : ''}${layerFormat(layerMean * layer.scale)}` })}`}`,
        ].join('\n'),
  );
  // The half-dials: the disk always, the CPU and the memory of its machine where the cluster has agents ("—" where one is missing).
  interface Dial {
    key: 'disk' | 'cpu' | 'ram';
    name: string;
    share: number | null;
    fill: Level | '';
    tip: string;
  }
  const dials = $derived.by((): Dial[] => {
    const out: Dial[] = [{ key: 'disk', name: t('tile.g.disk'), share: used, fill, tip: diskTip }];
    if (!health?.agents) return out;
    const silent = f?.source === 'agent_down';
    const cpu = f?.cpu ?? null;
    const ram = f?.ram ?? null;
    out.push({
      key: 'cpu',
      name: t('tile.g.cpu'),
      share: cpu,
      fill: cpu === null ? '' : level(cpu, LOAD_THRESHOLDS),
      tip: cpu === null ? t(silent ? 'tile.tip.cpuMute' : 'tile.tip.cpuNone', { id: b.id }) : t('tile.tip.cpu', { id: b.id, pct: pct(cpu * 100) }),
    });
    out.push({
      key: 'ram',
      name: t('tile.g.ram'),
      share: ram,
      fill: ram === null ? '' : level(ram, LOAD_THRESHOLDS),
      tip: ram === null ? t('tile.tip.ramNone', { host: b.host }) : t('tile.tip.ram', { id: b.id, pct: pct(ram * 100), host: f?.host ?? b.host }),
    });
    return out;
  });
  const muteSince = $derived(f?.source === 'agent_down' && f.since ? timeOfDay(f.since) : null);
  const offText = $derived(simLost ? t('map.simLost') : offlineSince ? t('tile.offlineSince', { time: timeOfDay(offlineSince) }) : t('tile.offline'));

  const label = $derived.by(() => {
    const lines = [t('map.tile', { id: b.id, host: b.host, port: b.port })];
    if (stale && b.stale_since) {
      const [since, cycle] = [timeOfDay(b.stale_since), timeOfDay(b.stale_since, true)];
      lines.push(b.values_at ? t('map.tileStale', { since, cycle, values: timeOfDay(b.values_at, true) }) : t('map.tileStaleFirst', { since, cycle }));
    }
    if (isolated) lines.push(t('map.tileFenced'));
    lines.push(gone ? t('map.tileLost', { n: num(b.replicas) }) : t('map.tileRoles', { leaders: num(b.leaders), followers: num(b.followers), out: num(b.out_of_isr) }));
    if (b.adding) lines.push(t('map.tileAdding', { n: num(b.adding) }));
    if (used !== null) lines.push(t('map.tileDisk', { pct: pct(used * 100), free: bytes(b.disk_usable) }));
    if (!idle) {
      lines.push(`${t('tile.g.produced')} : ${produced.text}`);
      lines.push(`${t('tile.g.read')} : ${read.text}`);
    }
    if (layer) lines.push(layerTip.replace('\n', ' : '));
    if (hot.length) lines.push(t('tile.hot', { what: hotNames }));
    if (b.bytes > 0) lines.push(t('map.tileData', { bytes: bytes(b.bytes) }));
    if (b.quorum_leader) lines.push(t('map.tileQuorum'));
    if (b.odd?.length) lines.push(t('identity.tile', { what: b.odd.map((o) => t(`identity.tile.${o}` as Key)).join(', ') }));
    return lines.join('\n');
  });

  // The half-dial: a path drawn up to the share of a length of 100.
  const arc = 'M3 14A11 11 0 0 1 25 14';
</script>

{#snippet replicasBar(cls: 'bar' | 'mb', hotRow: boolean)}
  <span class={cls} class:hot={hotRow} aria-hidden="true">
    <i class="seg leaders" style:--x={0} style:--w={leaders}></i>
    <i class="seg followers" style:--x={leaders} style:--w={followers}></i>
    <i class="seg out" style:--x={leaders + followers} style:--w={out}></i>
    <i class="seg adding" style:--x={leaders + followers + out} style:--w={adding}></i>
    {#if cls === 'bar' && replicasTick !== null}<u style:left="{replicasTick * 100}%"></u>{/if}
  </span>
{/snippet}

{#snippet gauge(cls: string, bar: Bar, hotRow: boolean)}
  <span class="bar {cls}" class:hot={hotRow} aria-hidden="true">
    {#if bar.share !== null}<i style:--s={bar.share}></i>{/if}
    {#if bar.tick !== null}<u style:left="{bar.tick * 100}%"></u>{/if}
  </span>
{/snippet}

{#snippet microBars()}
  <span class="mbs" aria-hidden="true">
    {@render replicasBar('mb', isHot('replicas', 'leaders'))}
    <span class="mb" class:hot={isHot('disk')}>{#if used !== null && !idle}<i class="d {fill}" style:--s={used}></i>{/if}</span>
    <span class="mb c-in" class:hat={produced.estimated} class:hot={isHot('produced')}>{#if produced.share !== null && !idle}<i style:--s={produced.share}></i>{/if}</span>
    <span class="mb c-out" class:hot={isHot('read')}>{#if read.share !== null && !idle}<i style:--s={read.share}></i>{/if}</span>
  </span>
{/snippet}

{#snippet layerMark(own = true)}
  {#if layer}
    <!-- On the line of the name of a small tile the mark has no bubble of its own: the bubble of the tile says the layer too. -->
    <span class="lay" class:top={layer.top === b.id} class:off={!!layer.off} use:tip={own ? layerTip : ''} data-testid={`tile-layer-${b.id}`} data-layer={layer.id}>
      <span class="lb" aria-hidden="true">
        {#if layerValue !== null}<i style:--s={layerFill(layer, b.id)}></i>{/if}
        {#if layerMean !== null}<u style:left="{layerMean * 100}%"></u>{/if}
      </span>
      {#if !dense}<span class="lv">{layerText}</span>{#if layer.id === 'flow'}<span class="sr"> {t('tile.g.read')}</span>{/if}{/if}
    </span>
  {/if}
{/snippet}

<div
  bind:this={root}
  class="tile {size}"
  class:lost={gone}
  class:hatch-lost={gone}
  class:fenced={isolated}
  class:sim={simLost}
  class:hatch-sim={simLost}
  class:stale
  class:hatch-stale={stale}
  class:lv-warn={lv === 'warn'}
  class:lv-bad={lv === 'bad'}
  class:dense
  class:hotspot={hot.length > 0}
  class:lit
  class:dim
  class:pulse-a={pulse === 1}
  class:pulse-b={pulse === 2}
  data-testid={`map-broker-${b.id}`}
  data-lost={gone}
  data-fenced={isolated}
  data-lit={lit}
  data-dim={dim}
  data-sim-lost={simLost}
  data-stale={stale}
  data-adding={b.adding}
  data-hot={hot.join(' ')}
  data-fill={fill}
  data-level={lv}
  data-open={open}
>
  <a
    class="body"
    {href}
    data-menu-node={onopen ? `b:${b.id}` : undefined}
    onclick={(e) => {
      if (!onopen || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      onopen();
    }}
    use:tip={label} aria-label={t('map.tile', { id: b.id, host: b.host, port: b.port })}>
    {#if dense}
      {#if b.quorum_leader}<span class="quorum" aria-hidden="true">◆</span>{/if}
      {@render microBars()}
      {#if b.out_of_isr > 0 && !idle}<span class="out-badge" data-testid={`out-${b.id}`}></span>{/if}
    {:else}
      <span class="bh">
        {#if full}<span class="kw">{t('tile.broker')}</span>{/if}
        <b class="bn">{b.id}</b>
        {#if full}<CurveIcon name="broker" size={16} testid={`broker-icon-${b.id}`} />{/if}
        {#if b.quorum_leader}
          <span class="marks" aria-label={t('map.tileQuorum')}>
            {#if full}<CurveIcon name="brain" size={15} testid={`broker-brain-${b.id}`} />{/if}
            <span class="quorum">◆</span>
          </span>
        {/if}
        {#if !full && hot.length}<CurveIcon name="caution" size={12} testid={`broker-hot-icon-${b.id}`} />{/if}
        {#if !full}{@render layerMark(false)}{/if}
        {#if b.out_of_isr > 0 && !idle}<span class="out-badge" data-testid={`out-${b.id}`}>{num(b.out_of_isr)}</span>{/if}
      </span>
      {#if full}
        {#if idle}
          <div class="offt" class:simt={simLost}>{offText}</div>
        {:else if hot.length}
          <div class="hotl" use:tip={t('tile.hotTip')} data-testid={`broker-hot-${b.id}`}><CurveIcon name="caution" size={13} /> {t('tile.hot', { what: hotNames })}</div>
        {/if}
        {#if muteSince && !idle}<div class="dnote" data-testid={`broker-agent-mute-${b.id}`}>{t('tile.agentMute', { time: muteSince })}</div>{/if}
        <div class="dials">
          {#each dials as d (d.key)}
            <div class="dl" class:hot={isHot(d.key)} class:off={idle || d.share === null} use:tip={d.tip} data-testid={`dial-${d.key}-${b.id}`} data-fill={d.fill}>
              <svg class="dial" width="28" height="16" viewBox="0 0 28 16" aria-hidden="true">
                <path class="trk" d={arc} />
                {#if d.share !== null && !idle}<path class="c-{d.fill}" d={arc} pathLength="100" stroke-dasharray="{Math.min(1, d.share) * 100} 200" />{/if}
              </svg>
              <span class="dv">{idle || d.share === null ? '—' : pct(d.share * 100)}</span>
              <span class="dn">{d.name}</span>
            </div>
          {/each}
        </div>
        <div class="rows">
          <div class="g" class:hot={isHot('replicas', 'leaders')}>
            <span class="gn" use:tip={replicasTip}><CurveIcon name="copies" size={14} testid={`tile-icon-replicas-${b.id}`} /><span class="gt">{t('tile.g.replicas')}</span></span>
            {#if idle}<span class="bar"></span>{:else}{@render replicasBar('bar', isHot('replicas', 'leaders'))}{/if}
            <span class="gv" use:tip={replicasTip}>{idle ? '—' : t('tile.roles', { leaders: num(b.leaders), followers: num(b.followers) })}{#if !idle}<span class="sr"> ({roles})</span>{/if}</span>
          </div>
          <div class="g rate" class:hat={produced.estimated && !idle} class:hot={isHot('produced')}>
            <span class="gn" use:tip={produced.tip}><CurveIcon name="net-in" size={14} testid={`tile-icon-produced-${b.id}`} /><span class="gt">{t('tile.g.produced')}</span></span>
            {#if idle}<span class="bar"></span>{:else}{@render gauge('c-in', produced, isHot('produced'))}{/if}
            <span class="gv" class:mute={produced.share === null || idle} use:tip={produced.tip} data-testid={`tile-produced-${b.id}`}>{idle ? '—' : produced.text}</span>
          </div>
          <div class="g rate" class:hat={read.estimated && !idle} class:hot={isHot('read')}>
            <span class="gn" use:tip={read.tip}><CurveIcon name="net-out" size={14} testid={`tile-icon-read-${b.id}`} /><span class="gt">{t('tile.g.read')}</span></span>
            {#if idle}<span class="bar"></span>{:else}{@render gauge('c-out', read, isHot('read'))}{/if}
            <span class="gv" class:mute={read.share === null || idle} use:tip={read.tip} data-testid={`tile-read-${b.id}`}>{idle ? '—' : read.text}</span>
          </div>
        </div>
      {:else}
        {@render microBars()}
      {/if}
    {/if}
    <!-- The mark of the layer: on a line of its own with the curve on a full tile and under the bars of a dense one; a small tile (a rack
         of twelve brokers) carries it on the line of its name, a third line cost 14 px a broker and pushed the rack under the fold. -->
    {#if (full || dense) && (layer || (cells && lames && !idle))}
      <div class="lm">
        {#if full || dense}{@render layerMark()}{/if}
        {#if full && !idle && cells && lames}<span class="mc" data-testid={`tile-curve-${b.id}`}><Spark {cells} from={lames.from} step={lames.step} w={120} h={16} testid={`tile-curve-spark-${b.id}`} /></span>{/if}
      </div>
    {/if}
    {#if full && stale && b.stale_since}<span class="flag">{t('map.stale', { time: timeOfDay(b.stale_since) })}</span>{/if}
    {#if full && isolated}<span class="flag fence" data-testid={`map-fenced-${b.id}`}><CurveIcon name="fence" size={13} testid={`map-fenced-icon-${b.id}`} /> {t('map.fenced')}</span>{/if}
  </a>
  {#if !dense && onsim}
    <button class="whatif bolt" aria-label={t('sim.ask.broker', { name: b.id })} use:tip={t('sim.ask.broker', { name: b.id })} data-testid={`sim-broker-${b.id}`} onclick={onsim}>
      <Icon name="bolt" size={13} />{#if full}<span class="bolt-label">{t('sim.whatIf')}</span>{/if}
    </button>
  {/if}
</div>

<style>
  .tile[data-open='true'] {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-ring);
  }
  .tile {
    position: relative;
    container: tile / inline-size;
    min-width: 0;
    border-radius: 6px;
    background-color: var(--tile);
    border: 1px solid var(--tile-border);
    transition:
      opacity 320ms var(--ease),
      border-color 320ms var(--ease),
      background-color 320ms var(--ease),
      box-shadow 320ms var(--ease);
  }
  .tile:hover {
    border-color: var(--border-strong);
  }
  .body {
    display: block;
    position: relative;
    padding: 0.3rem 0.4rem 0.38rem;
    color: inherit;
    text-decoration: none;
    border-radius: inherit;
  }
  .bh {
    display: flex;
    align-items: center;
    gap: 0.22rem;
    min-height: 22px;
    min-width: 0;
    /* In a tile narrower than its name (a phone), the name is cut in the tile, it does not spill on the page. */
    overflow: hidden;
    /* Clear of the bolt, on the right. */
    padding-right: 1.6rem;
  }
  .full .bh {
    padding-right: 0;
  }
  .kw {
    font-size: 0.62rem;
    color: var(--muted);
    white-space: nowrap;
  }
  .bn {
    font-size: 1.25rem;
    line-height: 1;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    min-width: 1.5rem;
  }
  .compact .body {
    padding: 0.15rem 0.35rem 0.2rem;
  }
  .compact .bh {
    min-height: 16px;
  }
  .compact .bn {
    font-size: 1rem;
    min-width: 0;
  }
  .compact .mbs {
    margin-top: 0;
    gap: 1px;
  }
  .marks {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
  }
  .quorum {
    font-size: 0.55rem;
    color: var(--muted);
  }

  /* The bolt: in the corner of the card, its words when there is room. */
  .bolt {
    position: absolute;
    top: 0.3rem;
    right: 0.4rem;
    z-index: 1;
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    padding: 0 0.3rem;
    font-size: 0.64rem;
    white-space: nowrap;
    background: var(--panel);
  }
  .compact .bolt {
    padding: 0.05rem 0.2rem;
    opacity: 0.75;
    top: 0.2rem;
    right: 0.25rem;
  }
  .compact .bolt:hover,
  .compact .bolt:focus-visible {
    opacity: 1;
  }
  /* The words of the bolt come from 195 px of card: a card of 1,920 px (206 px) has them, as in the mock-up. */
  @container tile (max-width: 195px) {
    .bolt-label {
      display: none;
    }
  }

  .hotl,
  .offt,
  .dnote {
    margin-top: 0.1rem;
    font-size: 0.66rem;
    line-height: 1.3;
  }
  .hotl {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    font-weight: 500;
    color: var(--warn-ink);
  }
  .offt {
    white-space: nowrap;
    font-weight: 500;
    color: var(--bad-ink);
  }
  .offt.simt {
    color: var(--muted);
  }
  .dnote {
    font-style: italic;
    color: var(--muted);
  }

  /* The half-dial of the disk. */
  .dials {
    display: flex;
    justify-content: flex-end;
    margin-top: 0.2rem;
  }
  .dials {
    gap: 0.3rem;
  }
  .dl {
    flex: 1 1 0;
    max-width: 58px;
    display: flex;
    flex-direction: column;
    align-items: center;
    line-height: 1.2;
    text-align: center;
    min-width: 0;
  }
  .dial {
    display: block;
    overflow: visible;
  }
  .dial path {
    fill: none;
    stroke-width: 4;
  }
  .dial .trk {
    stroke: color-mix(in srgb, var(--role-follower) 30%, transparent);
  }
  .dial path:not(.trk) {
    opacity: 0.78;
    transition: stroke-dasharray 420ms var(--ease);
  }
  .dial .c-ok {
    stroke: var(--ok);
  }
  .dial .c-warn {
    stroke: var(--warn);
  }
  .dial .c-bad {
    stroke: var(--bad);
  }
  .dl.hot .dial path:not(.trk) {
    opacity: 1;
    filter: saturate(1.3) brightness(0.9);
  }
  .dl.off {
    opacity: 0.6;
  }
  .dv {
    font-size: 0.64rem;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .dl.hot .dv {
    font-weight: 600;
  }
  .dn {
    font-size: 0.62rem;
    color: var(--muted);
  }

  /* The bars: replicas, in, out. On a narrow card the bar goes under its name and its value. */
  .rows {
    display: grid;
    gap: 3px;
    margin-top: 0.2rem;
  }
  .g {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
    gap: 2px 0.25rem;
    font-size: 0.72rem;
    line-height: 1.2;
  }
  .gn {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    color: var(--muted);
    min-width: 0;
  }
  .gv {
    grid-column: 2;
    grid-row: 1;
    justify-self: end;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 100%;
    font-size: 0.7rem;
  }
  .gv.mute {
    color: var(--muted);
  }
  .g .bar {
    grid-column: 1 / -1;
    grid-row: 2;
  }
  @container tile (min-width: 190px) {
    .g {
      grid-template-columns: 66px minmax(40px, 1fr) 70px;
      gap: 0 0.25rem;
      min-height: 17px;
    }
    .g .bar {
      grid-column: 2;
      grid-row: 1;
    }
    .gv {
      grid-column: 3;
    }
  }
  .bar {
    position: relative;
    display: block;
    height: 6px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--role-follower) 26%, transparent);
  }
  .seg {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: translateX(calc(var(--x) * 100%)) scaleX(var(--w));
    transition: transform 420ms var(--ease);
  }
  .seg.leaders {
    background: var(--role-leader);
  }
  .seg.followers {
    background: var(--role-follower);
  }
  .seg.adding {
    background: var(--role-moving);
  }
  /* Not on colour alone: stripes, and clipped rather than scaled to keep them. */
  .seg.out {
    transform: none;
    background: var(--role-out-pattern);
    clip-path: inset(0 calc((1 - var(--x) - var(--w)) * 100%) 0 calc(var(--x) * 100%));
    transition: clip-path 420ms var(--ease);
  }
  /* The throughput: one bar from the left, its width the share of the busiest broker. */
  .bar i:not(.seg) {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--s));
    transition: transform 420ms var(--ease);
    border-radius: inherit;
    background: var(--c);
    opacity: 0.66;
  }
  .c-in {
    --c: var(--series-4);
  }
  .c-out {
    --c: var(--series-3);
  }
  /* An estimate is hatched, not only lighter. */
  .hat .bar i:not(.seg),
  .mb.hat i {
    background: repeating-linear-gradient(135deg, var(--c) 0 2px, color-mix(in srgb, var(--c) 35%, transparent) 2px 4px);
  }
  /* The mean of the cluster. */
  .bar u {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 1.5px;
    margin-left: -0.75px;
    background: var(--text);
    opacity: 0.65;
    text-decoration: none;
  }
  .bar.hot .seg,
  .bar.hot i:not(.seg) {
    opacity: 1;
    filter: saturate(1.3) brightness(0.9);
  }
  .g.hot .gv {
    font-weight: 600;
  }

  /* The mark of the layer: under the figures, a bar on the scale of the layer, a tick at the mean of the cluster, the broker with the highest value outlined. */
  /* The mark of the layer and the curve share one line. */
  .lm {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s1);
  }
  .mc {
    display: block;
    flex: none;
  }
  /* A very narrow tile (the map beside the curve of a job at 1500 px): the name of a bar leaves the eye, its drawn icon still
     names it and the bubble says it, so that the value reads whole instead of being cut. */
  @container tile (max-width: 95px) {
    .gt {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
  /* The curve is 120 px wide: a tile narrower than it (a phone, the column under the page) goes without, it does not spill on the page. */
  @container tile (max-width: 140px) {
    .mc {
      display: none;
    }
  }
  .lay {
    display: flex;
    align-items: center;
    flex: 1;
    min-width: 0;
    gap: var(--s1);
  }
  /* On the line of the name the mark never makes the line taller. */
  .bh .lay {
    max-height: 16px;
  }
  .bh .lay .lv {
    line-height: 1;
  }
  .lb {
    position: relative;
    flex: 1;
    min-width: 0;
    height: 5px;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--role-follower) 26%, transparent);
  }
  .lb i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--s));
    transition: transform 420ms var(--ease);
    border-radius: inherit;
    background: var(--accent);
  }
  .lb u {
    position: absolute;
    top: -1px;
    bottom: -1px;
    width: 1px;
    background: var(--text);
  }
  .lay.top .lb {
    box-shadow: 0 0 0 1px var(--accent);
  }
  .lay.off {
    opacity: 0.5;
  }
  .lv {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  /* The micro-bars of the compact card and of the cell. */
  .mbs {
    display: grid;
    gap: 2px;
    margin-top: 0.15rem;
  }
  .mb {
    position: relative;
    display: block;
    height: 3px;
    overflow: hidden;
    border-radius: 2px;
    background: color-mix(in srgb, var(--role-follower) 26%, transparent);
  }
  .mb i:not(.seg) {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--s));
    transition: transform 420ms var(--ease);
    background: var(--c);
    opacity: 0.66;
  }
  .mb i.d.ok {
    background: var(--ok);
  }
  .mb i.d.warn {
    background: var(--warn);
  }
  .mb i.d.bad {
    background: var(--bad);
  }
  .mb.hot i {
    opacity: 1;
    filter: saturate(1.3) brightness(0.9);
  }
  .out-badge {
    padding: 0 0.25rem;
    border-radius: 3px;
    font-size: 0.68rem;
    font-weight: 600;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    color: var(--on-out);
    background: var(--role-out);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  /* A card that does not answer: hatched and red, its gauges "—". */
  .lost {
    border-color: var(--bad);
  }
  .lost .bn {
    color: var(--bad-ink);
  }
  .lost .bar,
  .lost .mb,
  .sim .bar,
  .sim .mb {
    background: color-mix(in srgb, var(--muted) 16%, transparent);
  }
  .lost .mbs,
  .sim .mbs {
    opacity: 0.4;
  }
  .sim {
    border-color: var(--muted);
  }
  .sim .bn {
    color: var(--muted);
  }
  /* Set aside by the collection: the last figures it heard, greyed, hatched and dashed (not on colour alone). */
  .stale {
    border-style: dashed;
    border-color: var(--border-strong);
  }
  .stale .bn,
  .stale .gv {
    color: var(--muted);
  }
  .stale .bar,
  .stale .mb {
    filter: grayscale(1);
    opacity: 0.55;
  }
  /* The date rides on the top edge of the card, clear of the bolt. */
  .flag {
    position: absolute;
    top: -0.5rem;
    right: 1.7rem;
    padding: 0 0.4rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--panel);
    color: var(--muted);
    font-size: 0.68rem;
    line-height: 1.35;
    white-space: nowrap;
    pointer-events: none;
  }
  /* Isolated: the amber of a warning, an outline, a tint and a bar of the same hue, and its flag; a lost broker
     stays red and hatched. A cell has no flag: its amber outline on the left says it. */
  .fenced {
    border-color: var(--warn);
    background-color: color-mix(in srgb, var(--warn) 9%, var(--tile));
    box-shadow: inset 3px 0 0 var(--warn);
  }
  .fenced .bar,
  .fenced .mb {
    background: color-mix(in srgb, var(--warn) 28%, transparent);
  }
  .fenced .seg.out {
    background: repeating-linear-gradient(135deg, var(--warn) 0 3px, transparent 3px 6px);
  }
  .flag.fence {
    display: flex;
    align-items: center;
    gap: 0.2rem;
    border-color: var(--warn);
    color: var(--warn-ink);
    font-weight: 600;
  }
  /* A hot point: an amber edge, and a tint on the small ones. */
  .hotspot:not(.fenced) {
    border-color: var(--warn);
  }
  .hotspot.compact,
  .hotspot.dense {
    background-color: color-mix(in srgb, var(--warn) 9%, var(--tile));
  }
  .lit {
    border-color: var(--lit, var(--text));
    box-shadow: 0 0 0 1px var(--lit, var(--text));
  }
  .dim {
    opacity: 0.32;
  }

  /* One pulse when the figures change, never a permanent one. */
  .pulse-a {
    animation: tile-pulse-a 900ms var(--ease) 1;
  }
  .pulse-b {
    animation: tile-pulse-b 900ms var(--ease) 1;
  }

  /* A cell of the dense map: the four micro-bars alone, the same colours as the card, so that the legend holds.
     No container: the figures never come. */
  .tile.dense {
    container: none;
    height: 1.15rem;
    border-radius: 3px;
  }
  .dense .body {
    display: block;
    height: 100%;
    padding: 2px;
    border-radius: 2px;
  }
  .dense .mbs {
    height: 100%;
    margin-top: 0;
    gap: 1.5px;
    grid-template-rows: repeat(4, minmax(0, 1fr));
  }
  .dense .mb {
    height: auto;
    border-radius: 1px;
  }
  .tile.dense.lost {
    background-color: color-mix(in srgb, var(--bad) 22%, var(--tile));
  }
  .tile.dense.fenced {
    background-color: color-mix(in srgb, var(--warn) 22%, var(--tile));
  }
  .tile.dense.sim {
    background-color: color-mix(in srgb, var(--muted) 18%, var(--tile));
  }
  /* A share of one replica in hundreds would not show: out of the ISR gets a striped end of its own. */
  .dense .out-badge {
    position: absolute;
    top: 2px;
    right: 2px;
    bottom: 2px;
    width: 0.5rem;
    padding: 0;
    overflow: hidden;
    border-radius: 1px;
    background: var(--role-out-pattern);
  }
  .dense .quorum {
    position: absolute;
    left: 3px;
    top: 50%;
    z-index: 1;
    padding: 0 1px;
    border-radius: 2px;
    transform: translateY(-50%);
    line-height: 1.2;
    color: var(--text);
    background: var(--tile);
  }
  @keyframes tile-pulse-a {
    0% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--text) 55%, transparent);
    }
    100% {
      box-shadow: 0 0 0 9px transparent;
    }
  }
  @keyframes tile-pulse-b {
    0% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--text) 55%, transparent);
    }
    100% {
      box-shadow: 0 0 0 9px transparent;
    }
  }
  /* The level of the broker served by the server: an edge in its color (a left bar: not on the color alone). */
  .tile.lv-warn:not(.lost):not(.fenced):not(.sim):not(.stale) {
    border-color: var(--warn);
    box-shadow: inset 3px 0 0 var(--warn);
  }
  .tile.lv-bad:not(.lost):not(.fenced):not(.sim):not(.stale) {
    border-color: var(--bad);
    box-shadow: inset 3px 0 0 var(--bad);
  }
</style>
