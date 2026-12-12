<script module lang="ts">
  /** Above this many brokers the map turns dense: a line per machine, a cell per broker. */
  export const DENSE_ABOVE = 64;
</script>

<script lang="ts">
  // The physical map: one column per rack, one box per machine, one
  // tile per broker. A problem clicked in the panel lights its brokers, dims
  // the rest and widens its rack; a simulation greys what it loses. A big
  // cluster gets the dense map: the same racks side by side, one line per
  // machine, one coloured cell per broker, its figures in the tooltip.
  import { flip } from 'svelte/animate';
  import type { ClusterMap, MapRack, MapMachine, Scope, Severity } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import type { MapFocus } from '../lib/issues';
  import { motion } from '../lib/prefs.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import type { Health } from '../lib/brokerHealth.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import BrokerTile, { type TileSize } from './BrokerTile.svelte';
  import { DEFAULT_LAYER, type Layer } from '../lib/physique/layers';
  import CurveIcon from './CurveIcon.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import RestartReady from './versions/RestartReady.svelte';

  let {
    map,
    base,
    link,
    health = null,
    offline,
    agents = false,
    only,
    focus,
    severity,
    simLost,
    changed,
    generation,
    onsim,
    layers,
    layerId,
    curve,
    onopen,
    openId,
  }: {
    map: ClusterMap;
    /** Path of the cluster: /c/<id>. */
    base: string;
    /** Builds a link that keeps the date, the filter and the simulation. */
    link: (path: string) => string;
    /** The figures of each broker with their means, read by the page. */
    health?: Health | null;
    /** When each broker that is out of the layout went offline (ms), by the problem that says it. */
    offline?: Map<number, number>;
    /** The cluster reads agents: the cards can have a CPU and a RAM. */
    agents?: boolean;
    /** Zoom: only this rack, or only this machine. */
    only?: { rack?: string; machine?: string };
    focus?: MapFocus | null;
    severity?: Severity;
    simLost?: Set<number> | null;
    changed: Set<number>;
    generation: number;
    onsim: (scope: Scope, name: string) => void;
    /** Every layer of the map (a9), in the order of the blocks. Absent: the map of the v33, no layer, no blocks (the four previews of a gesture). */
    layers?: Layer[];
    /** The layer drawn (`layer` of the address); the default one when unknown. */
    layerId?: string;
    /** The view of the mini-curve of the full cards (a11); absent: none. */
    curve?: { cluster: string; at?: number; win?: string | null };
    /** A plain click on a blade (a14): its card opens in the column. Absent: the blade leads to the broker (the four previews of a gesture). */
    onopen?: (id: number) => void;
    /** The broker whose card is open. */
    openId?: number | null;
  } = $props();

  const layer = $derived(layers ? (layers.find((l) => l.id === layerId) ?? layers.find((l) => l.id === DEFAULT_LAYER)) : undefined);
  // A layer that cannot be drawn stays proposed, switched off, with its reason in a bubble.
  const layerChoices = $derived<Choice<string>[]>((layers ?? []).map((l) => ({ value: l.id, text: t(l.label as Key), off: !!l.off, why: l.off && l.offReason ? t(l.offReason as Key) : undefined })));

  // The question « prêt à redémarrer ? » of a machine, drawn under the map; the cluster is the last part of `base`.
  let readyMachine = $state('');
  // A map read at a date does not answer « ready to restart? »: the answer is about now.
  const atDate = $derived(!!router.query.get('at'))
  const clusterId = $derived(decodeURIComponent(base.split('/').filter(Boolean).pop() ?? ''));

  const racks = $derived.by((): MapRack[] => {
    const all = map.racks ?? [];
    if (only?.rack !== undefined) return all.filter((d) => d.name === only.rack);
    if (only?.machine !== undefined) {
      const rack = all.find((d) => d.machines.some((m) => m.name === only.machine));
      return rack ? [{ ...rack, machines: rack.machines.filter((m) => m.name === only.machine) }] : [];
    }
    return all;
  });

  const brokers = $derived(racks.reduce((n, d) => n + d.machines.reduce((k, m) => k + m.brokers.length, 0), 0));
  const noRack = $derived(racks.length === 1 && racks[0].name === '');
  // Lighting every broker would say nothing.
  const everyBroker = $derived((map.racks ?? []).reduce((n, d) => n + d.machines.reduce((k, m) => k + m.brokers.length, 0), 0));
  const hasFocus = $derived(!!focus && focus.brokers.size > 0 && focus.brokers.size < everyBroker);
  // Few brokers get full cards with their figures; many get compact ones.
  const roomy = $derived(brokers <= 16);
  // A rack or a machine asked for by name keeps the detailed drawing, whatever its size.
  const dense = $derived(!only && brokers > DENSE_ABOVE);
  // The machines of a cluster share a prefix (kafka-, kafka-prod-): the lines drop it.
  const prefix = $derived.by(() => {
    const names = (map.racks ?? []).flatMap((d) => d.machines.map((m) => m.name));
    if (names.length < 2) return 0;
    let common = names[0];
    for (const n of names) while (!n.startsWith(common)) common = common.slice(0, -1);
    return Math.max(common.lastIndexOf('-'), common.lastIndexOf('.'), common.lastIndexOf('_')) + 1;
  });
  const short = (name: string) => name.slice(prefix) || name;
  const labelChars = $derived(Math.min(14, Math.max(2, ...racks.flatMap((d) => d.machines.map((m) => short(m.name).length)))));
  // The cells of a rack line up on its widest machine.
  const cols = (d: MapRack) => Math.max(1, ...d.machines.map((m) => m.brokers.length));
  // The server sorts the names as text (a1, a10, a2): the lines go by the numbers in them.
  const natural = new Intl.Collator(undefined, { numeric: true });
  const lines = (d: MapRack) => [...d.machines].sort((a, b) => natural.compare(a.name, b.name));

  // The rack of the problem takes the room, the others narrow down:
  // the tracks of a grid transition, the tiles reflow inside.
  const zoomed = $derived(hasFocus && !only ? focus?.rack : undefined);
  const columns = $derived.by(() => {
    if (racks.length > 4) return `repeat(auto-fit, minmax(${dense ? 220 : 240}px, 1fr))`;
    return racks.map((d) => (d.name === zoomed ? '2.3fr' : '1fr')).join(' ');
  });

  const machineLit = (m: MapMachine) => m.brokers.some((b) => focus?.brokers.has(b.id));
  const rackLit = (d: MapRack) => d.machines.some(machineLit);
  const machineSim = (m: MapMachine) => !!simLost && m.brokers.length > 0 && m.brokers.every((b) => simLost.has(b.id));
  const rackSim = (d: MapRack) => !!simLost && d.machines.every(machineSim);
  const count = (d: MapRack) => d.machines.reduce((k, m) => k + m.brokers.length, 0);
  // The brokers the collection sets aside until its next cycle, among those shown.
  const mute = $derived(racks.reduce((n, d) => n + d.machines.reduce((k, m) => k + m.brokers.filter((b) => b.stale_since && !b.lost).length, 0), 0));

  const help = $derived.by(() => {
    const text = t('map.help', { max: num(map.max_replicas) });
    return dense ? `${text}\n${t('map.helpDense', { n: DENSE_ABOVE })}` : text;
  });
  const sizeOf = (full: boolean): TileSize => (dense ? 'dense' : full ? 'full' : 'compact');

  function pulseOf(id: number): number {
    return changed.has(id) ? (generation % 2) + 1 : 0;
  }
</script>

<section class="map" class:simulated={!!simLost} aria-label={t('map.title')} data-testid="cluster-map" data-severity={hasFocus ? severity : undefined}>
  <div class="head">
    <h2>{t('map.title')}</h2>
    <Info text={help} />
    {#if layer}
      <!-- The layer of the map: blocks to switch, on the line of the title of the map (the bar of the home keeps its one line, and a rack
           of twelve brokers stays above the fold at 1280 x 800: a line of their own cost 70 px). -->
      <div class="layers" data-testid="map-layers">
        <span class="lt">{t('phys.layer.title')}</span>
        <Blocks bare label={t('phys.layer.title')} choices={layerChoices} value={layer.id} onchange={(v) => router.set({ layer: v === DEFAULT_LAYER ? null : v })} name="map-layer" />
      </div>
    {/if}
    <div class="legend" data-testid="map-legend">
      <span><span class="sw" style:background="var(--role-leader)"></span>{t('map.legend.leaders')}</span>
      <span><span class="sw" style:background="var(--role-follower)"></span>{t('map.legend.followers')}</span>
      <span><span class="sw" style:background="var(--role-out-pattern)"></span>{t('map.legend.outOfIsr')}</span>
      <span><span class="sw" style:background="var(--role-moving)"></span>{t('map.legend.adding')}</span>
      {#if layer}<span data-testid="map-legend-layer">{t('phys.layer.legend', { layer: `${layer.approx && !layer.off ? '≈ ' : ''}${t(layer.label as Key)}` })}</span>{/if}
      <span><span class="tick"></span>{t('map.legend.mean')}</span>
      <span>{t('map.legend.full')}</span>
      {#if agents}
        <span data-testid="map-legend-exact">{t('map.legend.exact')}</span>
      {:else}
        <span data-testid="map-legend-estimated"><span class="est">≈</span> {t('map.legend.estimated')}</span>
      {/if}
      <span>{t('map.legend.dial')}</span>
      {#if !roomy || dense}<span data-testid="map-legend-micro">{t('map.legend.micro')}</span>{/if}
      <span class="hotk"><CurveIcon name="caution" size={13} testid="map-legend-hot-icon" />{t('map.legend.hot')}</span>
      <span><CurveIcon name="brain" size={14} testid="map-legend-brain-icon" />{t('map.legend.controller')}</span>
      <span><span class="diamond">◆</span>{t('map.legend.quorum')}</span>
      <span data-testid="map-legend-fenced"><span class="fence"><CurveIcon name="fence" size={13} testid="map-legend-fenced-icon" /></span>{t('map.legend.fenced')}</span>
      {#if !agents}<span class="note" data-testid="map-legend-noagents">{t('map.legend.noAgents')}</span>{/if}
    </div>
  </div>
  {#if brokers === 0}
    <p class="muted empty">{t('map.empty')}</p>
  {:else}
    <div class="racks" style:grid-template-columns={columns}>
      {#each racks as rack (rack.name)}
        <section
          class="rack"
          class:lost={rack.lost}
          class:sim={rackSim(rack)}
          class:bare={noRack}
          class:dim={hasFocus && !rackLit(rack)}
          data-testid={`map-rack-${rack.name}`}
          data-lost={rack.lost}
          animate:flip={{ duration: motion(420) }}
        >
          {#if !noRack}<span class="rail l" aria-hidden="true"></span><span class="rail r" aria-hidden="true"></span>{/if}
          {#if !noRack}
            <header>
              {#if rack.name}
                <a class="name" href={link(`${base}/rack/${enc(rack.name)}`)} aria-label={rack.name}><CurveIcon name="rack" size={18} /><span class="kw">{t('map.kw.rack')}</span> {rack.name}</a>
              {:else}
                <span class="name"><CurveIcon name="rack" size={18} /> {t('map.noRack')}</span>
              {/if}
              {#if rack.lost && rack.machines.length > 1}
                <span class="flag">{t('map.rackLost')}</span>
              {:else}
                <span class="muted sub">{tn('fact.brokers', count(rack))}</span>
              {/if}
              <span class="spacer"></span>
              {#if rack.name}
                <button
                  class="whatif"
                  aria-label={t('sim.ask.rack', { name: rack.name })}
                  use:tip={t('sim.ask.rack', { name: rack.name })}
                  data-testid={`sim-rack-${rack.name}`}
                  onclick={() => onsim('rack', rack.name)}
                >
                  <Icon name="bolt" size={13} /><span class="label">{t('sim.whatIf')}</span>
                </button>
              {/if}
            </header>
          {/if}
          {#if dense}
            <div class="rows" style:--cols={cols(rack)} style:--label="{labelChars}ch">
              {#each lines(rack) as m (m.name)}
                <div
                  class="row"
                  class:lost={m.lost}
                  class:sim={machineSim(m)}
                  class:lit={hasFocus && machineLit(m)}
                  class:dim={hasFocus && rackLit(rack) && !machineLit(m)}
                  data-testid={`map-machine-${m.name}`}
                  data-lost={m.lost}
                >
                  <span class="handle" aria-hidden="true"></span>
                  <a class="name" href={link(`${base}/m/${enc(m.name)}`)} aria-label={m.name} use:tip={m.lost ? `${m.name} · ${t('map.machineLost')}` : m.name}>{short(m.name)}</a>
                  {#each m.brokers as b (b.id)}
                    <BrokerTile
                      broker={b}
                      max={map.max_replicas}
                      href={link(`${base}/b/${b.id}`)}
                      size={sizeOf(false)}
                      {health}
                      offlineSince={offline?.get(b.id)}
                      lit={hasFocus && !!focus?.brokers.has(b.id)}
                      dim={hasFocus && machineLit(m) && !focus?.brokers.has(b.id)}
                      simLost={!!simLost?.has(b.id)}
                      pulse={pulseOf(b.id)}
                      {layer}
                      {curve}
                      onopen={onopen && (() => onopen(b.id))}
                      open={openId === b.id}
                    />
                  {/each}
                  {#if !atDate}
                  <button
                    class="whatif"
                    aria-label={t('ready.ask.machine', { name: m.name })}
                    aria-pressed={readyMachine === m.name}
                    use:tip={t('ready.ask.machine', { name: m.name })}
                    data-testid={`ready-machine-${m.name}`}
                    onclick={() => (readyMachine = readyMachine === m.name ? '' : m.name)}
                  >
                    <Icon name="check" size={13} />
                  </button>
                  {/if}
                  <button
                    class="whatif"
                    aria-label={t('sim.ask.machine', { name: m.name })}
                    use:tip={t('sim.ask.machine', { name: m.name })}
                    data-testid={`sim-machine-${m.name}`}
                    onclick={() => onsim('machine', m.name)}
                  >
                    <Icon name="bolt" size={13} />
                  </button>
                </div>
              {/each}
            </div>
          {:else}
            <div class="machines">
              {#each rack.machines as m (m.name)}
                <section
                  class="machine"
                  class:lost={m.lost}
                  class:sim={machineSim(m)}
                  class:zoomed={!!zoomed && focus?.machine === m.name}
                  class:dim={hasFocus && rackLit(rack) && !machineLit(m)}
                  data-testid={`map-machine-${m.name}`}
                  data-lost={m.lost}
                  animate:flip={{ duration: motion(420) }}
                >
                  <span class="handle" aria-hidden="true"></span>
                  <header>
                    <a class="name" href={link(`${base}/m/${enc(m.name)}`)} aria-label={m.name} use:tip={m.name}><CurveIcon name="host" size={15} /><span class="kw">{t('map.kw.host')}</span> <span class="nm">{m.name}</span></a>
                    {#if m.lost}<span class="flag">{t('map.machineLost')}</span>{/if}
                    <span class="spacer"></span>
                    {#if !atDate}
                    <button
                      class="whatif"
                      aria-label={t('ready.ask.machine', { name: m.name })}
                      aria-pressed={readyMachine === m.name}
                      use:tip={t('ready.ask.machine', { name: m.name })}
                      data-testid={`ready-machine-${m.name}`}
                      onclick={() => (readyMachine = readyMachine === m.name ? '' : m.name)}
                    >
                      <Icon name="check" size={13} />
                    </button>
                    {/if}
                    <button
                      class="whatif"
                      aria-label={t('sim.ask.machine', { name: m.name })}
                      use:tip={t('sim.ask.machine', { name: m.name })}
                      data-testid={`sim-machine-${m.name}`}
                      onclick={() => onsim('machine', m.name)}
                    >
                      <Icon name="bolt" size={13} />
                    </button>
                  </header>
                  <div
                    class="tiles"
                    class:roomy={roomy || (!!zoomed && focus?.machine === m.name)}
                    class:four={m.brokers.length === 4}
                    class:few={m.brokers.length < 4}
                    style:--n={m.brokers.length}
                  >
                    {#each m.brokers as b (b.id)}
                      <div class="slot" animate:flip={{ duration: motion(420) }}>
                        <BrokerTile
                          broker={b}
                          max={map.max_replicas}
                          href={link(`${base}/b/${b.id}`)}
                          size={sizeOf(roomy || (!!zoomed && focus?.machine === m.name))}
                          {health}
                          offlineSince={offline?.get(b.id)}
                          lit={hasFocus && !!focus?.brokers.has(b.id)}
                          dim={hasFocus && machineLit(m) && !focus?.brokers.has(b.id)}
                          simLost={!!simLost?.has(b.id)}
                          pulse={pulseOf(b.id)}
                          {layer}
                          {curve}
                          onopen={onopen && (() => onopen(b.id))}
                          open={openId === b.id}
                          onsim={() => onsim('broker', String(b.id))}
                        />
                      </div>
                    {/each}
                  </div>
                </section>
              {/each}
            </div>
          {/if}
        </section>
      {/each}
    </div>
    {#if readyMachine && !atDate}
      {#key readyMachine}<RestartReady cluster={clusterId} unit={{ machine: readyMachine }} onclose={() => (readyMachine = '')} />{/key}
    {/if}
    {#if mute > 0}<p class="mute" data-testid="map-mute">{tn('map.mute', mute)}</p>{/if}
  {/if}
</section>

<style>
  .map {
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.2rem 0.9rem;
    margin-bottom: var(--s1);
    min-height: 1.6rem;
  }
  h2 {
    margin: 0;
    font-size: 0.95rem;
  }
  .layers {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .lt {
    font-size: var(--t1);
    color: var(--muted);
  }
  .mute {
    margin: 0.5rem 0 0;
    font-size: 0.8rem;
    color: var(--muted);
  }
  .legend {
    flex: 1 0 100%;
    margin: 0;
    gap: 0.1rem var(--s2);
    font-size: 0.76rem;
  }
  .legend .sw {
    width: 0.7rem;
    height: 0.45rem;
    border-radius: 2px;
    margin-right: 0.25rem;
    vertical-align: 0.05rem;
  }
  .fence,
  .hotk :global(.picto) {
    margin-right: 0.25rem;
    vertical-align: -0.15rem;
  }
  .legend > span {
    display: inline-flex;
    align-items: center;
  }
  .tick {
    display: inline-block;
    width: 1.5px;
    height: 10px;
    margin-right: 0.3rem;
    background: var(--text);
    opacity: 0.7;
  }
  .est {
    margin-right: 0.2rem;
    font-weight: 600;
  }
  .legend .note {
    font-style: italic;
  }
  /* The kind of the object before its name: small and muted, "Rack dc-a", "Host kafka-a". */
  .kw {
    font-size: 0.62rem;
    font-weight: 400;
    color: var(--muted);
  }
  .diamond {
    font-size: 0.55rem;
    margin-right: 0.25rem;
    vertical-align: 0.08rem;
  }
  .racks {
    display: grid;
    gap: 0.6rem;
    align-items: start;
    transition: grid-template-columns 420ms var(--ease);
  }
  .empty {
    padding: 2rem 1rem;
    text-align: center;
  }
  /* The rack is a chassis: two uprights (the rails) down the sides, its name on top, a foot under the last drawer. */
  .rack {
    container: rack / inline-size;
    position: relative;
    min-width: 0;
    padding: var(--s1) calc(var(--s3) + var(--s1)) var(--s3);
    border-radius: var(--r2);
    background: var(--surface-2);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow);
    transition:
      opacity 320ms var(--ease),
      border-color 320ms var(--ease);
  }
  .rail {
    position: absolute;
    top: var(--s1);
    bottom: var(--s1);
    width: var(--s2);
    border-radius: var(--r1);
    background: repeating-linear-gradient(to bottom, var(--border-strong) 0 2px, transparent 2px var(--s3));
    pointer-events: none;
  }
  .rail.l {
    left: var(--s1);
  }
  .rail.r {
    right: var(--s1);
  }
  .rack.bare {
    padding: 0;
    background: none;
    border: none;
    box-shadow: none;
  }
  .rack > header {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0 0.15rem var(--s1);
    min-height: 1.25rem;
  }
  .name {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--text);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .name .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .sub {
    font-size: 0.78rem;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  @container rack (max-width: 270px) {
    .sub,
    .label {
      display: none;
    }
  }
  .flag {
    color: var(--on-bad);
    background: var(--bad);
    border-radius: 3px;
    padding: 0 0.35rem;
    font-size: 0.72rem;
    font-weight: 600;
    white-space: nowrap;
  }
  .machines {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 232px), 1fr));
    gap: var(--s1);
  }
  .machine {
    container: machine / inline-size;
    min-width: 0;
    position: relative;
    padding: var(--s2);
    border-radius: var(--r1);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    box-shadow: inset 0 -4px 0 var(--border);
    transition:
      opacity 320ms var(--ease),
      border-color 320ms var(--ease),
      background-color 320ms var(--ease);
  }
  /* The drawer's handle, on the right of its front. */
  .handle {
    position: absolute;
    bottom: var(--s1);
    right: var(--s2);
    width: var(--s5);
    height: var(--s1);
    border-radius: 2px;
    background: var(--border-strong);
    pointer-events: none;
  }
  .row .handle {
    top: 50%;
    right: 2px;
    width: var(--s1);
    height: 60%;
    transform: translateY(-50%);
  }
  .machine.zoomed {
    grid-column: 1 / -1;
  }
  .machine > header {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    min-height: 1.25rem;
    margin-bottom: var(--s1);
  }
  .machine .name {
    font-size: 0.8rem;
    font-weight: 500;
    color: var(--muted);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 100px), 1fr));
    gap: var(--s1);
  }
  .tiles.roomy {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 150px), 1fr));
    gap: 0.4rem;
  }
  /* No orphan: the usual machine of four brokers makes a square or a line. */
  .tiles.few:not(.roomy) {
    grid-template-columns: repeat(var(--n), minmax(0, 1fr));
  }
  .tiles.four {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .tiles.four.roomy {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  @container machine (min-width: 420px) {
    .tiles.four:not(.roomy) {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
  }
  @container machine (min-width: 860px) {
    .tiles.four.roomy {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
  }
  .slot {
    min-width: 0;
  }
  /* A broker is a blade slid into its drawer: square corners of the chart, a lit edge. */
  .slot :global(.tile),
  .row :global(.tile) {
    border-radius: var(--r1);
  }

  /* Dense: a line a machine, a cell a broker, the cells of a rack in columns. */
  .rows {
    display: grid;
    gap: 2px;
  }
  .row {
    position: relative;
    display: grid;
    grid-template-columns: var(--label) repeat(var(--cols), minmax(0, 6rem)) minmax(1.4rem, 1fr);
    align-items: center;
    gap: 3px;
    padding: 1px 3px;
    border: 1px solid transparent;
    border-radius: var(--r1);
    background: var(--surface);
    border-color: var(--border-strong);
    transition:
      opacity 320ms var(--ease),
      border-color 320ms var(--ease),
      background-color 320ms var(--ease);
  }
  .row .name {
    display: block;
    font-size: 0.74rem;
    font-weight: 500;
    color: var(--muted);
  }
  .row .whatif {
    grid-column: -2;
    justify-self: end;
    padding: 0 0.2rem;
    opacity: 0;
    transition: opacity var(--fast) var(--ease);
  }
  .row:hover .whatif,
  .row:focus-within .whatif {
    opacity: 1;
  }
  @media (hover: none) {
    .row .whatif {
      opacity: 0.8;
    }
  }
  .row.lit {
    background: color-mix(in srgb, var(--lit, var(--text)) 12%, transparent);
  }

  /* Lost: seen from far away. */
  .rack.lost {
    border: 2px solid var(--bad);
    padding: calc(var(--s2) - 1px) calc(var(--s3) + var(--s1) - 1px) calc(var(--s3) - 1px);
    background: color-mix(in srgb, var(--bad) 7%, var(--surface-2));
  }
  .machine.lost,
  .row.lost {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 7%, var(--surface));
  }
  .machine.lost .name,
  .row.lost .name {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .rack.lost > header .name {
    color: var(--bad-ink);
  }

  /* Simulated: another language than a real incident. */
  .simulated .racks {
    outline: 2px dashed var(--accent);
    outline-offset: 4px;
    border-radius: var(--radius-lg);
  }
  .machine.sim,
  .row.sim,
  .rack.sim {
    border-color: var(--border-strong);
  }
  .rack.sim .machine.sim,
  .rack.sim .row.sim {
    border-color: transparent;
  }

  /* What is not concerned steps back, once: the levels do not add up. */
  .dim {
    opacity: 0.38;
  }

  [data-severity='severe'] {
    --lit: var(--bad);
  }
  [data-severity='warn'] {
    --lit: var(--warn);
  }
</style>
