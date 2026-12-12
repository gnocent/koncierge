<script lang="ts">
  // The Résumé of a broker (provisional, lot P2): the indicators of what it holds and what passes through it, then the CPU, the memory and the
  // purge rate, which go to the gauges of the Santé pane (P3). Nothing is kept here: the page gives the broker, the figures of the cluster and the date.
  import { untrack, type Snippet } from 'svelte';
  import { api, type BrokerDetail, type ClusterMap, type Flow, type FlowNode } from '../../lib/api';
  import type { FlowCurve } from '../../lib/api/flow';
  import { keep } from '../../lib/links';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { brokerFlowColumns, type RackFlowNode } from '../../lib/physique/flow';
  import { panelCurves } from '../../lib/flowpanel';
  import { enc, href, router } from '../../lib/router.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import BrokerFlow from '../../components/physique/BrokerFlow.svelte';
  import FlowPanel from '../../components/FlowPanel.svelte';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { LOAD_THRESHOLDS } from '../../lib/brokerHealth.svelte';
  import type { Niveau } from '../../lib/frame.svelte';
  import { bytes, dateTime, num, pct, rate, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { level, type Level, type Thresholds } from '../../lib/limits';
  import { tip } from '../../lib/tip';
  import { bytesPerSecond, usualLine } from '../../lib/volume';
  import BrokerIdentity from '../../components/BrokerIdentity.svelte';
  import BrokerTile from '../../components/BrokerTile.svelte';
  import Deviation from '../../components/Deviation.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    health,
    used,
    diskLimits,
    simLost,
    stale,
    hrefOf,
    onsim,
    onside,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The map of the cluster, already read by the page: the rack, the machine and the blades beside this one. Null until it is read. */
    map?: ClusterMap | null;
    /** The figures of the brokers of the cluster, read by the page: the throughput, the CPU and the RAM of this one. */
    health: Health | null;
    /** The share of the fullest disk, when known. */
    used: number | null;
    diskLimits: Thresholds;
    /** The simulation of a loss includes this broker. */
    simLost: boolean;
    /** Set aside by the collection: the figures are the last it heard. */
    stale: boolean;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
    onsim?: () => void;
    /** Hands the detail of the node clicked in the flow to the column on the right (none: nothing is open). */
    onside?: (detail: Snippet | undefined) => void;
  } = $props();

  // « Ce qui passe par le broker » (S-3): one reading of the flow of the collection (never of the cluster), at the first draw of the pane and again
  // with the date and the window; its nodes carry their curves over the period of the band.
  const base = $derived(`/c/${enc(cluster)}`);
  const win = $derived(router.query.get('win'));
  let flow = $state.raw<Flow | null>(null);
  let flowOf = '';
  const poll = new Poll();
  $effect(() => {
    const [c, b, d, w] = [cluster, id, at, win];
    untrack(() => {
      if (flowOf !== `${c}|${b}|${d ?? ''}|${w ?? ''}`) flow = null;
      flowOf = `${c}|${b}|${d ?? ''}|${w ?? ''}`;
      const { cols, step } = periodColumns(w);
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.flow(c, { view: 'physical', replication: '1', broker: String(b), series: '1', cols: String(cols), from: String(to - cols * step * 1000), to: String(to) }, d, signal);
          if (!signal.aborted) flow = r;
        },
        d === undefined,
      );
    });
    return () => untrack(() => poll.stop());
  });
  const cols = $derived(brokerFlowColumns(flow, id));
  // A producer or a neighbour on the left produces; what is on the right reads: each takes the curve of its side first.
  const curves = $derived.by(() => {
    const out: Record<string, FlowCurve> = {};
    if (!cols || !flow) return out;
    const [p, r] = [flow.produced_series ?? {}, flow.read_series ?? {}];
    for (const n of [...cols.producers, ...cols.inbound]) if (p[n.id] ?? r[n.id]) out[n.id] = (p[n.id] ?? r[n.id])!;
    for (const n of [...cols.readers, ...cols.outbound]) if (r[n.id] ?? p[n.id]) out[n.id] = (r[n.id] ?? p[n.id])!;
    return out;
  });
  let picked = $state<string | null>(null);
  const chosen = $derived(cols && picked ? ([...cols.producers, ...cols.inbound, ...cols.readers, ...cols.outbound].find((n) => n.id === picked) ?? null) : null);
  // Another broker, another date: the node open does not follow.
  $effect(() => {
    void [cluster, id, at];
    untrack(() => (picked = null));
  });
  const select = (n: RackFlowNode) => (picked = picked === n.id ? null : n.id);
    const zoomOf = (n: FlowNode): string | null => (n.kind === 'broker' && n.id !== `b:${id}` ? keep(`${base}/b/${n.name}`, { at: at === undefined ? undefined : String(at), win: win ?? undefined }) : null);
  const filterOf = (n: FlowNode): string | null => (n.kind === 'group' || n.kind === 'producers' ? keep(`${base}/flow`, { q: n.name }) : null);
  const exitsOf = (n: FlowNode) => (n.kind === 'group' ? [{ key: 'groups', picto: 'people' as const, label: t('flow.exit.groups'), href: keep(`${base}/g/${enc(n.name)}`) }] : []);
  $effect(() => {
    onside?.(chosen && flow ? detail : undefined);
  });
  $effect(() => () => onside?.(undefined));

  // « Où il se trouve »: the rack of the broker and its machines, from the map the page already holds (no reading of its own). The machines and the
  // blades are capped (the budget of the first screen): the machine of the broker is always whole, the others share what room is left.
  const MAX_MACHINES = 6;
  const MAX_BLADES = 8;
  const rack = $derived(map?.racks.find((r) => r.machines.some((m) => m.brokers.some((b) => b.id === id))) ?? null);
  const machines = $derived.by(() => {
    if (!rack) return { shown: [], more: 0, moreBlades: 0 };
    const own = rack.machines.filter((m) => m.brokers.some((b) => b.id === id));
    const rest = rack.machines.filter((m) => !own.includes(m));
    let room = MAX_BLADES - own.reduce((n, m) => n + m.brokers.length, 0);
    let moreBlades = 0;
    const shown = [...own.map((m) => ({ m, brokers: m.brokers }))];
    for (const m of rest.slice(0, Math.max(0, MAX_MACHINES - own.length))) {
      const brokers = m.brokers.slice(0, Math.max(0, room));
      room -= brokers.length;
      moreBlades += m.brokers.length - brokers.length;
      if (brokers.length) shown.push({ m, brokers });
    }
    const hidden = rest.length - (shown.length - own.length);
    return { shown, more: Math.max(0, hidden), moreBlades };
  });

  // « Aller voir »: a shortcut to each other view of the broker, with a sentence of its state said from what the page already holds.
  type Go = { id: string; picto: 'copies' | 'gauge' | 'hourglass' | 'events' | 'people' | 'stamp'; title: string; say: string; href: string; testid: string };
  const goTo = $derived.by<Go[]>(() => {
    const disk = used === null ? t('phys.broker.go.health') : t(level(used, diskLimits) === 'ok' ? 'phys.broker.go.healthDisk' : 'phys.broker.go.healthDiskHigh', { pct: pct(used * 100) });
    return [
      { id: 'replicas', picto: 'copies', title: t('phys.broker.pane.replicas'), say: broker.out_of_isr > 0 ? t('phys.broker.go.replicasIsr', { n: num(broker.replicas), isr: num(broker.out_of_isr) }) : t('phys.broker.go.replicas', { n: num(broker.replicas), led: num(broker.leaders) }), href: hrefOf('replicas'), testid: 'broker-go-replicas' },
      { id: 'health', picto: 'gauge', title: t('phys.broker.pane.health'), say: stale ? t('phys.broker.go.healthMute', { at: broker.values_at ? timeOfDay(broker.values_at, true) : '—' }) : disk, href: hrefOf('health'), testid: 'broker-go-health' },
      { id: 'restarts', picto: 'hourglass', title: t('phys.broker.pane.restarts'), say: t(stale ? 'phys.broker.go.restartsMute' : 'phys.broker.go.restarts'), href: hrefOf('restarts'), testid: 'broker-go-restarts' },
      { id: 'activity', picto: 'events', title: t('phys.broker.pane.activity'), say: t('phys.broker.go.activity'), href: hrefOf('activity'), testid: 'broker-go-activity' },
      { id: 'groups', picto: 'people', title: t('broker.toTopology'), say: t('phys.broker.go.groups'), href: href(`${base}/org`, { tab: 'groups', as: 'topology', side: 'brokers', pick: String(broker.id), at: router.query.get('at') }), testid: 'broker-to-topology' },
      { id: 'version', picto: 'stamp', title: t('phys.broker.go.versionTitle'), say: t('phys.broker.go.version'), href: keep(`${base}/operations`, { block: 'versions' }), testid: 'broker-go-version' },
    ];
  });
  // The trend of the rates produced and read: the curve of the node of the broker in the flow already read (the collection, never the cluster).
  // Direction: the second half of the period against the first, a gap under a tenth of the larger one is « stable »; only the points present count.
  const ownCurve = (kind: 'produced' | 'read') => (kind === 'produced' ? flow?.produced_series : flow?.read_series)?.[`b:${id}`]?.cells;
  const trendOf = (cells: (number | null)[] | undefined): 'up' | 'down' | 'flat' | undefined => {
    if (!cells || cells.length < 4) return undefined;
    const h = Math.floor(cells.length / 2);
    const mean = (xs: (number | null)[]) => {
      const v = xs.filter((x): x is number => x !== null);
      return v.length ? v.reduce((a, b) => a + b, 0) / v.length : undefined;
    };
    const [a, b] = [mean(cells.slice(0, h)), mean(cells.slice(cells.length - h))];
    if (a === undefined || b === undefined) return undefined;
    return Math.abs(b - a) <= Math.max(a, b) * 0.1 ? 'flat' : b > a ? 'up' : 'down';
  };
  const trendLine = (kind: 'produced' | 'read') => {
    const cells = ownCurve(kind);
    return cells && cells.filter((v) => v !== null).length > 1 && flow?.series_from !== undefined && flow.series_step ? { serie: { cells, from: flow.series_from, step: flow.series_step }, tendance: trendOf(cells) } : {};
  };
  const roleShare = (n: number) => (broker.replicas > 0 ? (n / broker.replicas) * 100 : 0);

  // Each figure has its bubble: what it is, the mean of the cluster, whether it is exact or estimated, and the date.
  const f = $derived(health?.figures.get(id));
  const when = $derived(t('broker.tip.at', { date: at === undefined ? t('common.now') : dateTime(at) }));
  const meanOf = (pick: (x: NonNullable<typeof f>) => number | null) => {
    const v = [...(health?.figures.values() ?? [])].filter((x) => x.online).map(pick).filter((n): n is number => n !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
  };
  const said = (lines: (string | undefined)[]) => lines.filter(Boolean).join('\n');
  const rates = $derived.by(() => {
    if (!f || !health) return null;
    const noBytes = !health.live ? t('broker.tip.past') : f.source === undefined ? t('broker.tip.notRead') : '';
    const mean = (n: number | null) => (n === null ? '—' : bytesPerSecond(n));
    const cpuMean = meanOf((x) => x.cpu);
    const ramMean = meanOf((x) => x.ram);
    const share = (v: number | null) => (v === null ? '—' : pct(v * 100));
    return {
      produced: {
        text: f.produced === null ? '—' : `${f.producedEstimated ? '≈ ' : ''}${bytesPerSecond(f.produced)}`,
        tip: said([
          t('broker.tip.produced', { id }),
          f.produced === null ? (noBytes || t('vol.tip.unknown')) : t(f.producedEstimated ? 'broker.tip.estimated' : 'broker.tip.exact'),
          t('broker.tip.mean', { v: mean(health.mean.produced) }),
          usualLine(f.usualIn),
          when,
        ]),
      },
      read: {
        text: f.read === null ? '—' : `${f.readEstimated ? '≈ ' : ''}${bytesPerSecond(f.read)}`,
        tip: said([
          t('broker.tip.read', { id }),
          f.read === null
            ? f.source === 'agent_down'
              ? t('tile.tip.readMute', { id, since: f.since ? timeOfDay(f.since) : '—' })
              : f.produced !== null
                ? t('tile.tip.readRack', { id })
                : noBytes || t('tile.tip.readRack', { id })
            : t(f.readEstimated ? 'broker.tip.estimatedRead' : 'broker.tip.exact'),
          t('broker.tip.mean', { v: mean(health.mean.read) }),
          usualLine(f.usualOut),
          when,
        ]),
      },
      cpu: {
        text: share(f.cpu),
        level: f.cpu === null ? '' : level(f.cpu, LOAD_THRESHOLDS),
        tip: said([t('broker.tip.cpu', { id }), f.cpu === null ? t(f.source === 'agent_down' ? 'tile.tip.cpuMute' : 'tile.tip.cpuNone', { id }) : t('broker.tip.exact'), t('broker.tip.mean', { v: share(cpuMean) }), when]),
      },
      ram: {
        text: share(f.ram),
        level: f.ram === null ? '' : level(f.ram, LOAD_THRESHOLDS),
        tip: said([t('broker.tip.ram', { host: f.host }), f.ram === null ? t('tile.tip.ramNone', { host: f.host }) : t('broker.tip.exact'), t('broker.tip.mean', { v: share(ramMean) }), when]),
      },
    };
  });

  // A silent source marks every indicator « sans état »; otherwise only those that evaluate something carry a level.
  const mark = (n: Level): Niveau => (stale ? 'mute' : n);
  const mean = (v: number | undefined) => (health && v !== undefined ? num(Math.round(v)) : '—');
  const band = $derived.by<Indicateur[]>(() => {
    const out: Indicateur[] = [
      {
        id: 'leaders',
        valeur: num(broker.leaders),
        libelle: t('broker.leaders'),
        detail: t('phys.broker.sum.leadersDetail', { followers: num(broker.followers), replicas: num(broker.replicas), mean: mean(health?.mean.replicas) }),
        picto: 'crown',
        bulle: said([t('broker.tip.leaders'), t('broker.tip.followers'), t('broker.tip.mean', { v: mean(health?.mean.leaders) }), when]),
        niveau: stale ? 'mute' : undefined,
        href: hrefOf('replicas'),
        testid: 'broker-leaders',
      },
      {
        id: 'isr',
        valeur: num(broker.out_of_isr),
        libelle: t('broker.outOfIsr'),
        detail: t('phys.broker.sum.isrDetail', { replicas: num(broker.replicas) }),
        picto: 'copies',
        bulle: t('broker.tip.outOfIsr'),
        niveau: mark(broker.out_of_isr > 0 ? 'warn' : 'ok'),
        href: hrefOf('replicas'),
        testid: 'broker-out-of-isr',
      },
    ];
    if (used !== null)
      out.push({
        id: 'disk',
        valeur: pct(used * 100),
        libelle: t('broker.disk'),
        detail: broker.bytes ? t('phys.broker.sum.sizeDetail', { size: bytes(broker.bytes) }) : undefined,
        picto: 'disk',
        bulle: said([t('broker.tip.disk'), broker.bytes ? t('broker.tip.size') : undefined, when]),
        niveau: mark(level(used, diskLimits)),
        href: hrefOf('health'),
        testid: 'broker-disk',
      });
    if (rates) {
      out.push(
        { id: 'produced', valeur: rates.produced.text, libelle: t('tile.g.produced'), picto: 'net-in', bulle: rates.produced.tip, niveau: stale ? 'mute' : undefined, ...trendLine('produced'), suite: f?.producedEstimated ? undefined : produced, href: hrefOf('health'), testid: 'broker-produced' },
        { id: 'read', valeur: rates.read.text, libelle: t('tile.g.read'), picto: 'net-out', bulle: rates.read.tip, niveau: stale ? 'mute' : undefined, ...trendLine('read'), suite: f?.readEstimated ? undefined : read, href: hrefOf('health'), testid: 'broker-read' },
      );
    }
    if (broker.led_lag !== undefined)
      out.push({
        id: 'led-lag',
        valeur: num(broker.led_lag),
        libelle: t('broker.ledLag'),
        detail: t('phys.broker.sum.lagDetail', { leaders: num(broker.leaders) }),
        picto: 'hourglass',
        bulle: said([t('broker.tip.ledLag', { n: num(broker.leaders), time: timeOfDay(broker.at, true) }), t('broker.tip.estimateless')]),
        niveau: stale ? 'mute' : undefined,
        href: hrefOf('replicas'),
        testid: 'broker-led-lag',
      });
    return out;
  });
</script>

{#snippet produced()}<Deviation figure={f?.usualIn} unit="bytes" />{/snippet}
{#snippet read()}<Deviation figure={f?.usualOut} unit="bytes" />{/snippet}

{#snippet detail()}
  {#if chosen && flow}
    <FlowPanel
      node={chosen.node}
      title={chosen.kind === 'broker' ? t('phys.rf.broker', { id: chosen.broker ?? chosen.name }) : chosen.name}
      live={flow.live}
      at={flow.at}
      zoom={zoomOf(chosen.node)}
      filter={filterOf(chosen.node)}
      exits={exitsOf(chosen.node)}
      curves={panelCurves(flow, chosen.node)}
      onclose={() => (picked = null)}
    />
  {/if}
{/snippet}

<div class="strip" class:sim={simLost} class:hatch-stale={stale} data-anchor="figures">
  <Indicators items={band} testid="broker-indicators" />
</div>

{#if (rates && health?.agents) || broker.deleted_rate !== undefined}
  <div class="extra">
    {#if rates && health?.agents}
      <div class="figure" class:warn={rates.cpu.level === 'warn' || rates.cpu.level === 'bad'} use:tip={rates.cpu.tip} data-testid="broker-cpu"><b>{rates.cpu.text}</b><span>{t('tile.g.cpu')}</span></div>
      <div class="figure" class:warn={rates.ram.level === 'warn' || rates.ram.level === 'bad'} use:tip={rates.ram.tip} data-testid="broker-ram"><b>{rates.ram.text}</b><span>{t('tile.g.ram')}</span></div>
    {/if}
    {#if broker.deleted_rate !== undefined}
      <div class="figure rate" use:tip={said([t('broker.tip.deleted'), when])} data-testid="broker-deleted"><b>{t('inside.perSecond', { n: rate(broker.deleted_rate) })}</b><span>{t('broker.deleted')}</span></div>
    {/if}
  </div>
{/if}

<section class="bloc" aria-label={t('phys.bf.label')} data-testid="broker-flow-block">
  <h2>{t('phys.bf.label')}</h2>
  {#if cols}
    <BrokerFlow {cols} {curves} from={flow?.series_from ?? 0} step={flow?.series_step ?? 0} onselect={select} />
  {:else if poll.status === 'failed' && !flow}
    <p class="muted" data-testid="broker-flow-error">{t('phys.fv.error', { msg: poll.message })}</p>
  {:else if !flow}
    <p class="muted" data-testid="broker-flow-loading">{t('phys.fv.loading')}</p>
  {:else}
    <p class="muted" data-testid="broker-flow-empty">{t('phys.fv.empty')}</p>
  {/if}
</section>

<div class="duo">
<section class="bloc where" aria-label={t('phys.broker.where.title')} data-testid="broker-where">
  <h2>{t('phys.broker.where.title')}</h2>
  <h3 data-testid="broker-where-rack">{broker.rack ? t('phys.broker.where.rack', { rack: broker.rack }) : t('phys.broker.where.noRack')}</h3>
  {#if rack && map}
    <div class="machines">
      {#each machines.shown as { m, brokers } (m.name)}
        <div class="machine" class:own={m.brokers.some((b) => b.id === id)} data-testid={`broker-where-machine-${m.name}`}>
          <span class="mname">{m.name}</span>
          <div class="blades">
            {#each brokers as b (b.id)}
              <div class="blade" class:me={b.id === id} data-testid={`broker-where-blade-${b.id}`}>
                <BrokerTile broker={b} max={map.max_replicas} href={keep(`${base}/b/${b.id}`, { at: at === undefined ? undefined : String(at), win: win ?? undefined })} size="compact" {health} onsim={b.id === id ? onsim : undefined} />
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
    {#if machines.more > 0}<p class="muted" data-testid="broker-where-more">{t('phys.broker.where.more', { n: num(machines.more) })}</p>{/if}
    {#if machines.moreBlades > 0}<p class="muted" data-testid="broker-where-more-blades">{t('phys.broker.where.moreBlades', { n: num(machines.moreBlades) })}</p>{/if}
  {:else}
    <p class="machine own"><span class="mname" data-testid="broker-where-machine">{broker.machine}</span></p>
  {/if}
  <span class="muted">{t('phys.broker.where.replicas', { n: num(broker.replicas) })}</span>
  <div class="roles" role="img" aria-label={t('phys.broker.where.roles', { leaders: num(broker.leaders), followers: num(broker.followers), isr: num(broker.out_of_isr) })} data-testid="broker-where-roles">
    <i class="l" style:width="{roleShare(broker.leaders)}%"></i><i class="s" style:width="{roleShare(broker.followers)}%"></i>
  </div>
  <div class="legend">
    <span><i class="sw l"></i>{tn('tile.leaders', broker.leaders)}</span>
    <span><i class="sw s"></i>{tn('tile.followers', broker.followers)}</span>
    <span><i class="sw x"></i>{t('phys.broker.where.isr', { n: num(broker.out_of_isr) })}</span>
  </div>
</section>

<section class="bloc goto" aria-label={t('phys.broker.go.title')} data-testid="broker-goto">
  <h2>{t('phys.broker.go.title')}</h2>
  {#each goTo as g (g.id)}
    <a class="go" href={g.href} data-testid={g.testid}>
      <CurveIcon name={g.picto} size={18} testid="{g.testid}-icon" />
      <span class="gt"><b>{g.title}</b><span class="muted" data-testid="{g.testid}-say">{g.say}</span></span>
      <span aria-hidden="true">↗</span>
    </a>
  {/each}
</section>
</div>

<BrokerIdentity {broker} />

<style>
  .duo {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(22rem, 1fr));
    gap: var(--s3);
  }
  .go {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border-radius: var(--r2);
    color: var(--text);
    text-decoration: none;
  }
  .go:hover {
    background: var(--border);
  }
  .gt {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }
  .where h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .machines {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  .machine {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s2);
  }
  .mname {
    min-width: 7ch;
    font-size: var(--t2);
    color: var(--muted);
  }
  .blades {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  /* A tile has no width of its own (it fills its cell on the map): left to shrink in a row, it collapsed to nothing and its content spilled on the host name. */
  .blade {
    flex: 0 1 9rem;
    min-width: 7rem;
  }
  .blade.me {
    outline: 2px solid var(--accent);
    border-radius: var(--r2);
  }
  .roles {
    display: flex;
    height: 0.6rem;
    margin: var(--s1) 0;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .roles i.l,
  .sw.l {
    background: var(--accent);
  }
  .roles i.s,
  .sw.s {
    background: var(--muted);
  }
  .sw.x {
    background: var(--warn);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    font-size: var(--t2);
  }
  .sw {
    display: inline-block;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
  }
  .bloc {
    margin-bottom: var(--s3);
  }
  .bloc h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .strip {
    margin-bottom: var(--s3);
    border-radius: var(--r2);
  }
  .strip.sim {
    border: 2px dashed var(--accent);
  }
  .extra {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s5);
    margin-bottom: var(--s3);
    padding: 0 var(--s3);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
</style>
