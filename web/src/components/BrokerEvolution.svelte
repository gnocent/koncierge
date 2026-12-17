<script lang="ts" module>
  export type EvoMeasure = 'replicas' | 'leaders' | 'disk' | 'growth' | 'produced' | 'read' | 'cpu' | 'ram';
  export type EvoUnit = 'msgs' | 'bytes';
  const MEASURES: EvoMeasure[] = ['replicas', 'leaders', 'disk', 'growth', 'produced', 'read', 'cpu', 'ram'];
  /** What the measures that only an agent gives need. */
  const NEEDS_AGENT: EvoMeasure[] = ['cpu', 'ram'];
  // A link that starts from a rate or a curve leads to the Activity pane of the broker.
  const toActivity = (u: string) => u + (u.includes('?') ? '&' : '?') + 'tab=summary';
</script>

<script lang="ts">
  // The tab « Évolution » of the overview: the brokers over the period of the band, a row each, a block a machine (« Rack dc-a ·
  // Host kafka-a »). One measure at a time: the replicas, the leaders, the disk, what is produced and read, the CPU and the RAM.
  // The counts and the throughput are on the scale B around the median of the brokers (the aim is equality between them: a broker in
  // red takes more than the others, in blue less); the shares of a disk, of a CPU or of a memory are on the absolute scale A.
  // The measures that only an agent gives are hatched « sans agent » for a broker that has none, and greyed for a cluster that has
  // none at all, with the reason in a bubble.
  import { untrack } from 'svelte';
  import { api, type ClusterMap } from '../lib/api';
  import { layoutKey } from '../lib/brokerHealth.svelte';
  import { bytes, duration, num, pct, rate } from '../lib/format';
  import { growthScale, maxAbs, signed } from '../lib/growthScale';
  import { bytesPerSecond, cruiseScale, hourWhen, lastValue, median, percentScale } from '../lib/heat';
  import { t, type Key } from '../lib/i18n';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import { WorkBandsRead } from '../lib/workBandsRead.svelte';
  import WorkBandsNote from './operations/WorkBandsNote.svelte';
  import { eachBroker } from '../lib/reading.svelte';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import Heat, { type HeatBlock, type HeatRow, type Said } from './Heat.svelte';

  let {
    cluster,
    map,
    at,
    agents,
    link,
    base,
  }: {
    cluster: string;
    map: ClusterMap;
    at: number | undefined;
    /** The cluster reads agents. */
    agents: boolean;
    /** Keeps the date, the window and the simulation in a link. */
    link: (path: string) => string;
    base: string;
  } = $props();

  // The hours are slow: once a minute is plenty. Past this many brokers a row is thinner.
  const EVERY_MS = 60_000;
  const DENSE = 24;
  // The brokers' shares are judged on the scale of the cards: warm from 70 %, hot from 85 %.
  const SHARE = { warn: 0.7, bad: 0.85 };
  const GRID_KEYS = 200;

  const win = $derived(router.query.get('win'));
  const asked = $derived(router.query.get('measure'));
  // The tab opens on the produced: a broker without agent has its estimate (≈, from the partitions it leads), so there is something to see.
  const first: EvoMeasure = 'produced';
  const measure = $derived<EvoMeasure>(MEASURES.includes(asked as EvoMeasure) ? (asked as EvoMeasure) : first);
  const unit = $derived<EvoUnit>(router.query.get('unit') === 'bytes' ? 'bytes' : 'msgs');

  // The kind and the key of the series of a measure, for a broker (and the machine it runs on).
  function series(m: EvoMeasure, u: EvoUnit, id: number, host: string): { kind: 'broker_replicas' | 'broker_leaders' | 'broker_disk_ratio' | 'broker_disk' | 'broker_metric' | 'host_metric'; key: string } {
    switch (m) {
      case 'replicas':
        return { kind: 'broker_replicas', key: String(id) };
      case 'leaders':
        return { kind: 'broker_leaders', key: String(id) };
      case 'disk':
        return { kind: 'broker_disk_ratio', key: String(id) };
      case 'growth':
        return { kind: 'broker_disk', key: String(id) };
      case 'produced':
        return { kind: 'broker_metric', key: `${id}|${u === 'bytes' ? 'bytes_in' : 'messages_in'}` };
      case 'read':
        return { kind: 'broker_metric', key: `${id}|bytes_out` };
      case 'cpu':
        return { kind: 'broker_metric', key: `${id}|process_cpu` };
      case 'ram':
        return { kind: 'host_metric', key: `${host}|memory_used_ratio|` };
    }
  }

  /** The series of the estimate of a broker (`broker_est`, a counter), for the produced and the read. */
  const estKey = (m: EvoMeasure, u: EvoUnit, id: number) => `${id}|${m === 'read' ? 'bytes_out' : u === 'bytes' ? 'bytes_in' : 'messages_in'}`;

  interface Loaded {
    measure: EvoMeasure;
    unit: EvoUnit;
    from: number;
    step: number;
    cols: number;
    /** By broker; null: the broker has no measure at all. */
    cells: Map<number, (number | null)[] | null>;
    /** The brokers that have no agent (for the CPU and the memory: the one of their machine). */
    noAgent: Set<number>;
    /** The brokers whose row is an estimate (≈): the produced and the read of a broker without agent. */
    estimated: Set<number>;
  }
  const poll = new Poll();
  // undefined: not answered yet.
  let loaded = $state.raw<Loaded | undefined>(undefined);

  // The brokers of the map, as a key: the grid is read again when they change (the map of another date), not at each reading of the map.
  const layout = $derived(layoutKey(map));
  let loadedFor = '';
  // At a date in the past each image of a replay asks for another: the reading waits for it to stop for a moment. What was drawn stays
  // while the next reading runs, unless it is another cluster, measure, unit or period.
  const SETTLE_MS = 300;
  $effect(() => {
    const [c, d, m, u, w, a] = [cluster, at, measure, unit, win, agents];
    void layout;
    const timer = setTimeout(
      () =>
        untrack(() => {
          const kind = `${c}|${m}|${u}|${w}`;
          if (kind !== loadedFor) loaded = undefined;
          loadedFor = kind;
          poll.start(async (signal) => load(c, d, m, u, w, a, signal), d === undefined, EVERY_MS);
        }),
      d === undefined ? 0 : SETTLE_MS,
    );
    return () => clearTimeout(timer);
  });
  $effect(() => () => poll.stop());

  // The work of the period (operations, restarts seen, jobs of Koncierge), as bands on the grid.
  const work = new WorkBandsRead();
  $effect(() => {
    const [c, d, w] = [cluster, at, win];
    untrack(() => {
      const { cols, step } = periodColumns(w);
      work.start(c, d, cols * step * 1000);
    });
    return () => work.stop();
  });

  async function load(c: string, d: number | undefined, m: EvoMeasure, u: EvoUnit, w: string | null, a: boolean, signal: AbortSignal) {
    const { cols, step } = periodColumns(w);
    const to = d ?? Date.now();
    const ids: { id: number; host: string }[] = [];
    eachBroker(map, (b, host) => ids.push({ id: b.id, host }));
    const cells = new Map<number, (number | null)[] | null>(ids.map((b) => [b.id, null]));
    const noAgent = new Set<number>();
    const estimated = new Set<number>();
    const agentMeasure = NEEDS_AGENT.includes(m);
    // The CPU and the memory only an agent gives: not asked of a cluster that has none, every broker is "sans agent". Where there are
    // agents, the list of them tells the broker that has none (for the memory, its machine) from the one whose agent said nothing.
    if (agentMeasure && !a) for (const b of ids) noAgent.add(b.id);
    if (agentMeasure && a) {
      const list = await api.agents(c, signal).catch(() => null);
      if (list) {
        const [brokers, hosts] = [new Set(list.brokers.items.map((x) => x.name)), new Set(list.hosts.items.map((x) => x.name))];
        for (const b of ids) if (m === 'ram' ? !hosts.has(b.host) : !brokers.has(String(b.id))) noAgent.add(b.id);
      }
    }
    let from = to / 1000 - cols * step;
    const readKind = async (kind: 'broker_replicas' | 'broker_leaders' | 'broker_disk_ratio' | 'broker_disk' | 'broker_metric' | 'host_metric' | 'broker_est', keys: string[]) => {
      const rows = new Map<string, (number | null)[]>();
      for (let i = 0; i < keys.length; i += GRID_KEYS) {
        const g = await api.grid(c, kind, { keys: keys.slice(i, i + GRID_KEYS) }, to - cols * step * 1000, to, cols, d, signal, m === 'growth' ? 'growth' : undefined);
        from = g.from;
        for (const r of g.rows) rows.set(r.key, r.cells);
      }
      return rows;
    };
    // A series with no point at all is a broker with nothing to say, not a row of zeros.
    const has = (r: (number | null)[] | undefined): r is (number | null)[] => !!r && r.some((v) => v !== null);
    if (m === 'produced' || m === 'read') {
      // The agent's measure where the broker has one; else the estimate of the partitions it leads (≈). No estimate of the read is written
      // where the consumers may read from a replica of their rack: the row is empty then.
      const exact = a ? await readKind('broker_metric', ids.map((b) => series(m, u, b.id, b.host).key)) : new Map<string, (number | null)[]>();
      const est = await readKind('broker_est', ids.map((b) => estKey(m, u, b.id)));
      for (const b of ids) {
        const x = exact.get(series(m, u, b.id, b.host).key);
        const e = est.get(estKey(m, u, b.id));
        if (has(x)) cells.set(b.id, x);
        else if (has(e)) {
          cells.set(b.id, e);
          estimated.add(b.id);
        }
      }
    } else if (!agentMeasure || a) {
      const byKind = new Map<string, { id: number; key: string }[]>();
      for (const b of ids) {
        const s = series(m, u, b.id, b.host);
        byKind.set(s.kind, [...(byKind.get(s.kind) ?? []), { id: b.id, key: s.key }]);
      }
      for (const [kind, list] of byKind) {
        const rows = await readKind(kind as 'broker_metric', [...new Set(list.map((l) => l.key))]);
        for (const l of list) {
          const r = rows.get(l.key);
          cells.set(l.id, has(r) ? r : null);
        }
      }
    }
    if (!signal.aborted) loaded = { measure: m, unit: u, from, step, cols, cells, noAgent, estimated };
  }

  const fmt = (m: EvoMeasure, u: EvoUnit) => (v: number): string => {
    switch (m) {
      case 'disk':
      case 'cpu':
      case 'ram':
        return pct(v * 100);
      case 'growth':
        return signed(v, bytes);
      case 'produced':
        return u === 'bytes' ? bytesPerSecond(v) : `${rate(v)} msg/s`;
      case 'read':
        return bytesPerSecond(v);
      default:
        return num(Math.round(v));
    }
  };
  const name = (m: EvoMeasure) => t(`evo.m.${m}` as Key);

  // The scale: B around the median of the brokers for what is counted, A absolute for the shares. It follows what was loaded.
  const shown = $derived(loaded);
  const med = $derived(median([...(shown?.cells.values() ?? [])].flatMap((c) => c ?? [])));
  const scale = $derived.by(() => {
    if (!shown) return percentScale(SHARE);
    if (shown.measure === 'growth') return growthScale(maxAbs([...shown.cells.values()]), bytes);
    const f = fmt(shown.measure, shown.unit);
    return shown.measure === 'disk' || shown.measure === 'cpu' || shown.measure === 'ram' ? percentScale(SHARE) : cruiseScale(med, t('evo.median', { v: f(med) }));
  });

  const blocks = $derived.by((): HeatBlock[] => {
    if (!shown) return [];
    const f = fmt(shown.measure, shown.unit);
    const out: HeatBlock[] = [];
    for (const rack of map.racks)
      for (const m of rack.machines) {
        if (!m.brokers.length) continue;
        out.push({
          key: `${rack.name}/${m.name}`,
          title: `${rack.name ? `${t('map.kw.rack')} ${rack.name} · ` : ''}${t('map.kw.host')} ${m.name}`,
          rows: m.brokers.map<HeatRow>((b) => {
            const cells = shown.cells.get(b.id) ?? null;
            // The growth is told for the period (what the disk gained in all, signed); the others by their latest hour.
            const last = shown.measure === 'growth' ? (cells?.some((v) => v !== null) ? cells.reduce<number>((n, v) => n + (v ?? 0), 0) : undefined) : lastValue(cells);
            return {
              key: `b${b.id}`,
              label: `${t('tile.broker')} ${b.id}`,
              title: t('heat.in.broker', { id: b.id }),
              aria: t('evo.row', { id: b.id, what: name(shown.measure) }),
              cells,
              value: last === undefined ? undefined : `${shown.estimated.has(b.id) ? '≈ ' : ''}${f(last)}`,
              sub: shown.estimated.has(b.id) ? '≈' : undefined,
              na: cells ? undefined : shown.noAgent.has(b.id) ? t('heat.in.noAgent') : t('evo.noData'),
              href: toActivity(link(`${base}/b/${b.id}`)),
            };
          }),
        });
      }
    return out;
  });
  const count = $derived(blocks.reduce((n, b) => n + b.rows.length, 0));

  function describe(row: HeatRow, i: number, v: number): Said {
    return { title: row.title, when: hourWhen(shown?.from ?? 0, shown?.step ?? 3600, i), value: `${name(shown?.measure ?? measure)} : ${fmt(shown?.measure ?? measure, shown?.unit ?? unit)(v)}` };
  }

  const choices = $derived(
    MEASURES.map((m) => ({ key: m, text: name(m), off: !agents && (m === 'cpu' || m === 'ram'), why: !agents && (m === 'cpu' || m === 'ram') ? t('evo.off.agents') : undefined })),
  );
  function pick(key: EvoMeasure) {
    router.set({ measure: key === first ? null : key, unit: key === 'produced' ? router.query.get('unit') : null });
  }
</script>

<section class="panel zone evo" aria-label={t('evo.title')} data-testid="evolution" data-measure={measure}>
  <header>
    <div class="row tabs" role="group" aria-label={t('evo.measure.label')} data-testid="evo-measures">
      {#each choices as c (c.key)}
        <button
          class:off={c.off}
          aria-pressed={measure === c.key}
          aria-disabled={c.off}
          aria-label={c.why ? `${c.text}, ${c.why}` : c.text}
          use:tip={c.why}
          data-testid={`evo-measure-${c.key}`}
          onclick={() => !c.off && pick(c.key)}>{c.text}</button>
      {/each}
    </div>
    {#if measure === 'produced'}
      <div class="row tabs" role="group" aria-label={t('evo.unit.label')} data-testid="evo-units">
        <button aria-pressed={unit === 'msgs'} onclick={() => router.set({ unit: null })} data-testid="evo-unit-msgs">{t('evo.unit.msgs')}</button>
        <button aria-pressed={unit === 'bytes'} onclick={() => router.set({ unit: 'bytes' })} data-testid="evo-unit-bytes">{t('evo.unit.bytes')}</button>
      </div>
    {/if}
  </header>
  <p class="muted small note" data-testid="evo-note">
    {t(measure === 'growth' ? 'evo.noteGrowth' : 'evo.note', { step: duration(periodColumns(win).step * 1000) })}
    {#if shown && shown.estimated.size}<span data-testid="evo-note-estimated">{t('evo.noteEst')}</span>{/if}
    {#if measure === 'read'}<span data-testid="evo-note-read">{t('evo.noteRead')}</span>{/if}
  </p>
  {#if !agents && (measure === 'cpu' || measure === 'ram')}
    <p class="muted none" data-testid="evo-off">{t('evo.off.agents')}</p>
  {:else if poll.status === 'failed' && !shown}
    <p class="muted none" data-testid="evo-error">{t('common.error', { msg: poll.message })}</p>
  {:else if !shown}
    <p class="muted loading none">{t('common.loading')}</p>
  {:else if !count}
    <p class="muted none">{t('heat.in.nobroker')}</p>
  {:else}
    <Heat
      {blocks}
      {scale}
      from={shown.from}
      step={shown.step}
      hours={shown.cols}
      bands={work.bands}
      label={t('evo.label', { what: name(shown.measure) })}
      legend={t('evo.legend', { what: name(shown.measure) })}
      {describe}
      noHistoryText={(n) => t('heat.noHistory', { n })}
      testid="evo-heat"
      labelRem={4.8}
      valueRem={6.4}
      rowPx={count > DENSE ? 8 : 14} />
    <WorkBandsNote read={work} />
  {/if}
</section>

<style>
  .evo header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.3rem 1rem;
    margin-bottom: 0.4rem;
  }
  .note {
    margin: 0 0 0.4rem;
  }
  .tabs button {
    padding: 0.08rem 0.6rem;
    font-size: 0.84rem;
  }
  .tabs button.off {
    opacity: 0.5;
    cursor: not-allowed;
  }
  .none {
    margin: 0.4rem 0;
  }
</style>
