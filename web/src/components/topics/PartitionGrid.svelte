<script lang="ts">
  // The grid of the placement of a topic (D3 c2): the racks and their brokers on top, one row per partition, a tile where the
  // partition holds a replica. It scrolls past 12 rows and stops at `cap`, saying how many it shows. The page gives the placement
  // (`lib/topics/placement.ts`), the way of a tile and its words; the hovered copy is the page's too, so the strip that says it
  // (`topic-hover`) and the other copies that light up follow the same state.
  import Icon from '../Icon.svelte';
  import Spark from '../Spark.svelte';
  import { bytes, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { PlacementFacts } from '../../lib/topics/placement';
  import type { Placement, PlacementCell } from '../../lib/topics/placement';

  let {
    plan,
    href,
    brokerHref,
    say,
    hover = $bindable(null),
    cap = 200,
    marks = new Map(),
    sizes = null,
    groupColor = () => 'var(--accent)',
    elr = false,
  }: {
    plan: Placement;
    /** Where a click on the replica of a partition on a broker goes. */
    href: (partition: number, broker: number) => string;
    brokerHref: (broker: number) => string;
    /** What a replica says, on one line (the strip) and in its label. */
    say: (partition: number, cell: PlacementCell) => string;
    hover?: { p: number; b: number } | null;
    cap?: number;
    /** The position of each group on a partition (its offset), when the page has read them: a line on the log. */
    marks?: Map<number, { group: string; offset: number }[]>;
    /** The size of each partition over the period, one cell per column (null: not read): the micro-curve beside the gauge. */
    sizes?: { from: number; step: number; cells: Map<number, (number | null)[]> } | null;
    groupColor?: (group: string) => string;
    /** The ELR was read (Kafka 4.x), even empty: the legend says what its tiles mean. */
    elr?: boolean;
  } = $props();

  const brokers = $derived(plan.columns.flatMap((c) => c.brokers.map((b) => ({ ...b, rack: c.rack, key: c.key, lostRack: c.lost }))));
  /** The brokers of one machine, side by side under its name. */
  const machines = $derived.by(() => {
    const out: { key: string; name: string; lost: boolean; n: number }[] = [];
    for (const b of brokers) {
      const last = out[out.length - 1];
      if (last && last.key === `${b.key}/${b.machine}`) last.n++;
      else out.push({ key: `${b.key}/${b.machine}`, name: b.machine, lost: b.machineLost, n: 1 });
    }
    return out;
  });
  const withMachines = $derived(machines.some((m) => m.name !== ''));
  const rows = $derived(plan.rows.slice(0, cap));
  const lit = $derived(hover === null ? null : (plan.rows.find((r) => r.id === hover?.p) ?? null));
  const said = $derived.by(() => {
    const cell = hover && lit ? lit.cells.find((c) => c.broker === hover?.b) : undefined;
    return lit && cell ? say(lit.id, cell).split('\n').join(' · ') : '';
  });
  const some = (f: (r: Placement['rows'][number]) => boolean) => plan.rows.some(f);
  const moved = $derived(some((r) => r.facts.leaderMoved !== null));
  const broken = $derived(plan.ruleBroken > 0);
  const columns = $derived(`var(--grid-id) repeat(${brokers.length}, var(--grid-cell)) minmax(var(--grid-log), 1fr)`);
  const sizeTop = $derived(Math.max(0, ...plan.rows.map((r) => r.size ?? 0)));
  const sizeCap = $derived(Math.max(0, ...[...(sizes?.cells.values() ?? [])].flatMap((c) => c.map((v) => v ?? 0))));
  const at = (r: Placement['rows'][number], offset: number) => {
    const { start, end } = r.log;
    return start === undefined || end === undefined || end <= start ? 0 : Math.min(100, Math.max(0, ((offset - start) / (end - start)) * 100));
  };
  /** The facts of a row that are not obvious from its tiles, as words; a healthy partition says none. */
  const said_facts = (f: PlacementFacts): string[] => {
    const out: string[] = [];
    if (f.noLeader) out.push(t('donnees.grid.noLeader'));
    if (f.leaderMoved !== null) out.push(t('donnees.grid.leaderMoved', { b: f.leaderMoved }));
    if (f.underReplicated) out.push(t('donnees.grid.under'));
    if (f.adding) out.push(tn('donnees.grid.adding', f.adding));
    if (f.elr) out.push(t('donnees.grid.elr', { n: f.elr }));
    if (f.rule) out.push(t(`donnees.grid.rule.${f.rule}` as 'donnees.grid.rule.rack'));
    return out;
  };
</script>

<section class="grid" aria-label={t('topic.map')} data-testid="topic-grid">
  <div class="legend">
    <span><i class="part leader sample"></i>{t('topic.legend.leader')}</span>
    <span><i class="part follower sample"></i>{t('topic.legend.follower')}</span>
    <span><i class="part out_of_isr sample"></i>{t('topic.legend.out')}</span>
    <span><i class="part adding sample"></i>{t('topic.legend.adding')}</span>
    {#if moved}<span data-testid="map-legend-np"><i class="part leader np sample"></i>{t('topic.legend.notPreferred')}</span>{/if}
    {#if broken}<span data-testid="map-legend-rule"><i class="part follower rb sample"></i>{t('topic.legend.rule')}</span>{/if}
    {#if elr}<span data-testid="legend-elr"><i class="part elr sample"></i>{t('topic.legend.elr')}</span>{/if}
  </div>
  <p class="said" class:muted={!said} aria-live="polite" data-testid="topic-hover">{said || t('topic.hoverHint')}</p>
  <div class="scroll" class:long={rows.length > 12}>
    <div class="head" style:grid-template-columns={columns}>
      <span></span>
      {#each plan.columns as c (c.key)}
        <span class="rack" class:lost={c.lost} style:grid-column="span {c.brokers.length}">
          {#if c.unknown}<Icon name="rack" size={12} /> {t('grid.noRack')}{:else if c.rack}<Icon name="rack" size={12} /> {c.rack}{/if}
        </span>
      {/each}
      <span></span>
    </div>
    {#if withMachines}
      <div class="head" style:grid-template-columns={columns}>
        <span></span>
        {#each machines as m (m.key)}
          <span class="machine" class:lost={m.lost} class:hatch-lost={m.lost} style:grid-column="span {m.n}"><Icon name="machine" size={12} /> {m.name}</span>
        {/each}
        <span></span>
      </div>
    {/if}
    <div class="head" style:grid-template-columns={columns}>
      <span class="muted">{t('grid.partition')}</span>
      {#each brokers as b (b.id)}
        <a
          class="broker"
          class:lost={b.lost}
          class:hatch-lost={b.lost}
          class:idle={!b.copies}
          class:lit={!!lit?.cells.some((c) => c.broker === b.id)}
          href={brokerHref(b.id)}
          title={b.copies ? b.machine : [b.machine, t('topic.empty')].filter(Boolean).join(' · ')}
          data-testid={`topic-broker-${b.id}`}
          data-replicas={b.copies}
          data-lit={!!lit?.cells.some((c) => c.broker === b.id)}>{b.id}</a
        >
      {/each}
      <span class="muted log-title">{t('donnees.grid.log')}</span>
    </div>
    {#each rows as r (r.id)}
      {@const facts = said_facts(r.facts)}
      <div class="row" class:on={hover?.p === r.id} class:off={hover !== null && hover.p !== r.id} style:grid-template-columns={columns} data-testid={`topic-grid-row-${r.id}`}>
        <span class="num">p{r.id}</span>
        {#each brokers as b (b.id)}
          {@const cell = r.cells.find((c) => c.broker === b.id)}
          {#if cell}
            <a
              class="part {cell.role}"
              class:np={cell.role === 'leader' && r.facts.leaderMoved !== null}
              class:rb={r.facts.rule !== null}
              href={href(r.id, b.id)}
              aria-label={say(r.id, cell)}
              data-partition={r.id}
              data-role={cell.role}
              onpointerenter={() => (hover = { p: r.id, b: b.id })}
              onpointerleave={() => (hover = null)}
              onfocus={() => (hover = { p: r.id, b: b.id })}
              onblur={() => (hover = null)}>{cell.broker}</a
            >
          {:else}
            <span></span>
          {/if}
        {/each}
        <div class="log" data-testid={`topic-grid-log-${r.id}`} data-state={r.log.state}>
          <div class="line">
            <div class="track" class:empty={r.log.state !== 'filled'} title={r.log.state === 'unknown' ? t('donnees.grid.unknown') : `p${r.id} · ${num(r.log.start ?? 0)} → ${num(r.log.end ?? 0)}`}>
              {#if r.log.state === 'filled'}
                <i class="fill"></i>
                {#if r.facts.openTransaction !== null}
                  <i class="txn" style:left="{at(r, r.facts.openTransaction)}%" title={t('donnees.grid.txn', { offset: num(r.facts.openTransaction) })} data-testid={`topic-grid-txn-${r.id}`}></i>
                {/if}
                {#each marks.get(r.id) ?? [] as m (m.group)}
                  <i class="mark" style:left="calc({at(r, m.offset)}% - 1px)" style:background={groupColor(m.group)} title={t('donnees.grid.mark', { group: m.group, offset: num(m.offset) })}></i>
                {/each}
              {/if}
            </div>
            <span class="gauge" title={r.size === null ? t('donnees.grid.sizeUnknown') : t('donnees.grid.size', { size: bytes(r.size) })}><i style:width="{r.size !== null && sizeTop > 0 ? (r.size / sizeTop) * 100 : 0}%"></i></span>
            {#if sizes?.cells.get(r.id)}
              <Spark cells={sizes.cells.get(r.id) ?? []} from={sizes.from} step={sizes.step} max={sizeCap} w={56} h={16} fmt={bytes} testid={`topic-grid-spark-${r.id}`} />
            {/if}
          </div>
          <div class="axis muted">
            <span>{r.log.start === undefined ? '' : num(r.log.start)}</span>
            <span>{r.log.state === 'empty' ? t('donnees.grid.empty') : r.log.end === undefined ? '' : num(r.log.end)}</span>
          </div>
          {#if facts.length || r.facts.producers !== null}
            <p class="facts muted">
              {#if r.facts.producers !== null}<span>{tn('donnees.grid.producers', r.facts.producers)}</span>{/if}
              {#each facts as f (f)}<span>{f}</span>{/each}
            </p>
          {/if}
        </div>
      </div>
    {/each}
  </div>
  {#if plan.rows.length > rows.length}
    <p class="muted more" data-testid="topic-grid-more">{tn('grid.more', rows.length, { total: plan.rows.length })}</p>
  {/if}
</section>

<style>
  .grid {
    --grid-id: 3rem;
    --grid-cell: 2.5rem;
    --grid-log: 16rem;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s4);
    font-size: var(--t1);
  }
  .legend .part {
    width: 0.8rem;
    height: 0.8rem;
    margin-right: var(--s1);
    vertical-align: -0.12rem;
  }
  .said {
    margin: 0;
    min-height: 1.5em;
    font-size: var(--t2);
  }
  .scroll {
    overflow-x: auto;
  }
  .scroll.long {
    max-height: 26rem;
    overflow-y: auto;
  }
  .head,
  .row {
    display: grid;
    gap: var(--s1);
    align-items: center;
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
    width: max-content;
    min-width: 100%;
    transition: opacity 160ms var(--ease);
  }
  .head {
    border-top: 0;
    font-size: var(--t1);
  }
  .rack {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    border-bottom: 2px solid var(--border-strong);
    font-weight: 600;
  }
  .rack.lost {
    border-bottom-color: var(--bad);
  }
  .machine {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
  }
  .machine.lost {
    color: var(--bad-ink);
    border-bottom-color: var(--bad);
  }
  .broker {
    text-align: center;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--text);
    border-radius: var(--r1);
  }
  .broker.lost {
    color: var(--bad-ink);
  }
  .broker.idle {
    opacity: 0.55;
  }
  .broker.lit {
    box-shadow: inset 0 0 0 1px var(--text);
  }
  .num {
    font-family: var(--mono);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .log-title {
    padding-left: var(--s2);
  }
  .log {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding-left: var(--s2);
    font-size: var(--t1);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .track {
    position: relative;
    flex: 1;
    min-width: 4rem;
    height: 1.25rem;
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--surface-2);
    overflow: hidden;
  }
  .track.empty {
    background: var(--surface);
    border-style: dashed;
  }
  .fill {
    position: absolute;
    inset: 0;
    background: color-mix(in srgb, var(--accent) 35%, transparent);
  }
  .mark {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 3px;
    border-radius: var(--r1);
  }
  /* An open transaction: hatched from where it began to the end of the log, with a dashed edge. */
  .txn {
    position: absolute;
    top: 0;
    bottom: 0;
    right: 0;
    border-left: 2px dashed var(--text);
    background: repeating-linear-gradient(135deg, var(--text) 0 2px, transparent 2px 5px);
    opacity: 0.55;
  }
  .gauge {
    width: 4.5rem;
    height: 0.5rem;
    border-radius: var(--r1);
    background: var(--surface-2);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .gauge i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .axis {
    display: flex;
    justify-content: space-between;
    font-family: var(--mono);
    font-variant-numeric: tabular-nums;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: 0;
  }
  .row.off {
    opacity: 0.4;
  }
  .more {
    margin: 0;
    font-size: var(--t1);
  }
  /* Full = leader, outline = follower, striped = out of ISR: three ways to be read, in colour or not. */
  .part {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    justify-self: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    text-decoration: none;
  }
  .part.leader {
    background: var(--role-leader);
    color: #fff;
  }
  .part.follower {
    box-shadow: inset 0 0 0 1.5px var(--role-leader);
    color: var(--text);
  }
  .part.out_of_isr {
    background: var(--role-out-pattern);
    color: var(--on-out);
    text-shadow: 0 0 2px var(--role-out);
  }
  .part.adding {
    background: var(--role-moving);
    color: #fff;
  }
  .part.elr {
    border: 1.5px dashed var(--warn);
    color: var(--text);
  }
  /* Not preferred leader: orange ring; partition off the rule of the racks: red ring; both: the two rings. */
  .part.np {
    outline: 2px solid var(--warn);
    outline-offset: 1px;
  }
  .part.rb {
    outline: 2px solid var(--bad);
    outline-offset: 1px;
  }
  .part.np.rb {
    box-shadow:
      0 0 0 4px var(--surface),
      0 0 0 6px var(--warn);
  }
  .part:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .legend .part {
    cursor: default;
  }
</style>
