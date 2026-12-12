<script lang="ts">
  // The rebalances of a group over the period of the band (tab « Rééquilibrages » of the page of a group and of the crossing): the most
  // recent first, the one in progress at the head. A line says when, how long (or that it is not known), why, which generation, how many
  // partitions moved, the lag of the group from 30 min before to 30 min after (Spark) and what it did to the lag and to the read rate
  // (before → at worst). A rebalance seen only between two captures says so, and its length is not known. Opened, a line gives the members
  // before and after, the partitions that moved (a row for each member, a column for each partition: orange leaves it, blue arrives) and the
  // shortcuts to the history and to the flow at that hour. What a line needs beyond its event is read when it comes into view.
  import { untrack, type Snippet } from 'svelte';
  import CurveIcon from './CurveIcon.svelte';
  import type { Fact } from '../lib/factsList';
  import { api, type GroupDetail, type GroupEager, type StoredEvent } from '../lib/api';
  import { duration, num, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { eagerPhrase } from '../lib/groupSuite';
  import { rebalanceCause, rebalanceEvents, rebalanceLeaderOf } from '../lib/rebalances';
  import { assignSlow } from '../lib/topology';
  import { assignWords } from '../lib/topologyText';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';
  import Spark from './Spark.svelte';

  let {
    cluster,
    name,
    events,
    topics,
    open: going,
    eager,
    cut = false,
    now,
    selected,
    topic,
    historyHref,
    flowHref,
    items,
    row,
    bare = false,
  }: {
    cluster: string;
    name: string;
    /** The events of the group over the period (the list of its changes). */
    events: StoredEvent[];
    /** The topics it reads: the read rate is the sum of its pairs. */
    topics: string[];
    /** The note on the assignor that stops everyone (figure 6), when the server gives one. */
    eager?: GroupEager;
    /** A rebalance in progress: since when (ms) and why. */
    open?: { since?: number; cause: string };
    /** The list was cut at the most the read gives: only the most recent rebalances of the period are in it. */
    cut?: boolean;
    /** The date of the view (ms); the clock when absent. */
    now?: number;
    /** The event the address names (rb=): opened at the start. */
    selected?: number;
    /** On the crossing: only the rebalances that moved partitions of this topic. */
    topic?: string;
    historyHref: string;
    /** The flow at an hour (ms). */
    flowHref: (at: number) => string;
    /** In a frieze (the Activity of a group): the facts in order, the rebalances among them; the others are drawn by `row`. */
    items?: Fact[];
    row?: Snippet<[Fact]>;
    /** Without its own frame and title: the lines sit in the frieze of the page. */
    bare?: boolean;
  } = $props();

  // The lag is read from 30 min before to 30 min after, in 12 columns of 5 min.
  const AROUND_S = 1800;
  const COLS = 12;
  // A member that moved at most this many partitions of a topic is drawn in the diagram, the others are counted.
  const SHOWN_PARTS = 24;
  // A capture sees a rebalance within this many seconds.
  const MARGIN_S = 15;

  const rows = $derived(
    [...rebalanceEvents(events)]
      .sort((a, b) => b.ts_hi - a.ts_hi || b.id - a.id)
      .map((e) => {
        const exact = e.type === 'group_rebalanced';
        const dur = typeof e.details.duration_ms === 'number' ? e.details.duration_ms : 0;
        const to = e.ts_hi;
        return { e, exact, dur, to, from: exact ? (dur > 0 ? to - dur : to) : Math.min(e.ts_lo, to) };
      }),
  );

  let opened = $state<number[]>([]);
  $effect(() => {
    const id = selected;
    if (id !== undefined && !untrack(() => opened).includes(id)) opened = [...untrack(() => opened), id];
  });
  const toggle = (id: number) => (opened = opened.includes(id) ? opened.filter((x) => x !== id) : [...opened, id]);

  interface Detail {
    lag: (number | null)[] | null;
    read: (number | null)[] | null;
    before: GroupDetail | null;
    after: GroupDetail | null;
    /** Nothing more will come: the 30 minutes after the end are over. */
    complete: boolean;
  }
  let details = $state.raw<Record<number, Detail>>({});
  const clock = () => now ?? Date.now();
  // A line is read once the group has had 30 s to settle after its end (the members after it are read then), and read again while the
  // 30 minutes after it are not over (the lag and the read rate go on moving); once they are, it is not read again.
  const SETTLE_MS = 30_000;
  const wanted = new Set<number>();
  const busy = new Set<number>();

  /** The lag of the group and its read rate (the sum of its pairs, 200 a call) from 30 min before `toS` to 30 min after. */
  async function series(toS: number) {
    const [a, b] = [(toS - AROUND_S) * 1000, (toS + AROUND_S) * 1000];
    const pairs = topics.map((x) => `${name}|${x}`);
    const chunks = Array.from({ length: Math.ceil(pairs.length / 200) }, (_, i) => pairs.slice(i * 200, (i + 1) * 200));
    const [lag, read] = await Promise.all([
      api.grid(cluster, 'group_total', { keys: [name] }, a, b, COLS).then((g) => g.rows[0]?.cells ?? null, () => null),
      chunks.length
        ? Promise.all(chunks.map((ks) => api.grid(cluster, 'group_commit', { keys: ks }, a, b, COLS))).then(
            (grids) => {
              const rows = grids.flatMap((g) => g.rows);
              return Array.from({ length: COLS }, (_, i) => (rows.some((x) => x.cells[i] !== null) ? rows.reduce((n, x) => n + (x.cells[i] ?? 0), 0) : null));
            },
            () => null,
          )
        : Promise.resolve(null),
    ]);
    return { lag, read };
  }

  /** Reads what a line needs. */
  async function load(r: (typeof rows)[number]) {
    const id = r.e.id;
    if (clock() < r.to + SETTLE_MS || details[id]?.complete || busy.has(id)) return;
    busy.add(id);
    try {
      const [fromS, toS] = [Math.floor(r.from / 1000), Math.ceil(r.to / 1000)];
      const [{ lag, read }, before, after] = await Promise.all([
        series(toS),
        api.group(cluster, name, (fromS - MARGIN_S * 2) * 1000).catch(() => null),
        api.group(cluster, name, (toS + MARGIN_S * 2) * 1000).catch(() => null),
      ]);
      details = { ...details, [id]: { lag, read, before, after, complete: clock() >= r.to + AROUND_S * 1000 } };
    } finally {
      busy.delete(id);
    }
  }

  // A line is read when it comes into view, and the ones not yet settled or complete are tried again every minute.
  function seen(node: HTMLElement, r: (typeof rows)[number]) {
    const io = new IntersectionObserver((list) => {
      if (list.some((x) => x.isIntersecting)) {
        io.disconnect();
        wanted.add(r.e.id);
        void load(r);
      }
    });
    io.observe(node);
    return { destroy: () => io.disconnect() };
  }
  $effect(() => {
    const timer = setInterval(() => {
      for (const r of untrack(() => rows)) if (wanted.has(r.e.id)) void load(r);
      void loadOpen();
    }, 60_000);
    return () => clearInterval(timer);
  });

  // The rebalance in progress: its effect so far, when its start is known.
  let openSeries = $state.raw<{ lag: (number | null)[] | null; read: (number | null)[] | null } | null>(null);
  async function loadOpen() {
    const since = untrack(() => going?.since);
    if (since === undefined) return;
    openSeries = await series(Math.floor(clock() / 1000));
  }
  $effect(() => {
    if (going?.since !== undefined) void untrack(loadOpen);
    else openSeries = null;
  });

  type Owners = Map<string, string>;
  const ownersOf = (g: GroupDetail | null): Owners => {
    const out: Owners = new Map();
    for (const m of g?.group.members ?? []) for (const [tp, ps] of Object.entries(m.assigned ?? {})) for (const p of ps) out.set(`${tp}/${p}`, m.id);
    return out;
  };
  /** The partitions that changed hands between the two readings, by topic. */
  function moved(d: Detail | undefined): { topic: string; partition: number; from?: string; to?: string }[] | null {
    if (!d?.before || !d.after) return null;
    const [b, a] = [ownersOf(d.before), ownersOf(d.after)];
    const out: { topic: string; partition: number; from?: string; to?: string }[] = [];
    for (const k of new Set([...b.keys(), ...a.keys()])) {
      if (b.get(k) === a.get(k)) continue;
      const cut = k.lastIndexOf('/');
      out.push({ topic: k.slice(0, cut), partition: Number(k.slice(cut + 1)), from: b.get(k), to: a.get(k) });
    }
    return out.filter((x) => !topic || x.topic === topic).sort((x, y) => x.topic.localeCompare(y.topic) || x.partition - y.partition);
  }
  const byTopicOf = (list: NonNullable<ReturnType<typeof moved>>) => {
    const by = new Map<string, typeof list>();
    for (const x of list) by.set(x.topic, [...(by.get(x.topic) ?? []), x]);
    return [...by];
  };
  const byId = $derived(new Map(rows.map((r) => [`${r.e.ts_hi}:${r.e.id}`, r])));
  const shown = $derived(rows.filter((r) => !topic || (moved(details[r.e.id])?.length ?? 1) > 0));

  /** The value before the start, the worst one from it on (the highest for a lag, the lowest for a rate) and the one 15 minutes after the end. */
  function around(cells: (number | null)[] | null, from: number, to: number, worst: 'max' | 'min') {
    if (!cells) return null;
    const start = to - AROUND_S;
    const step = (2 * AROUND_S) / COLS;
    const at = (i: number) => start + (i + 0.5) * step;
    const before = [...cells.keys()].filter((i) => cells[i] !== null && at(i) < from / 1000).pop();
    const after = [...cells.keys()].filter((i) => cells[i] !== null && at(i) >= from / 1000).map((i) => cells[i] as number);
    if (before === undefined || !after.length) return null;
    // The column that holds the end plus 15 minutes: said when the period has gone so far.
    const k = Math.floor((to + 900 - start) / step);
    const later = k < COLS && at(k) <= clock() / 1000 && cells[k] !== null ? (cells[k] as number) : undefined;
    return { before: cells[before] as number, worst: worst === 'max' ? Math.max(...after) : Math.min(...after), later };
  }
  const rate = (v: number) => `${num(Math.round(v * 10) / 10)} msg/s`;

  const label = (g: GroupDetail | null) => (id: string) => g?.group.members?.find((m) => m.id === id) ?? null;
  const when = (r: (typeof rows)[number]) => (r.exact && r.dur > 0 ? `${timeOfDay(r.from)} – ${timeOfDay(r.to)}` : timeOfDay(r.to));
  const count = (v: unknown) => (Array.isArray(v) ? v.length : 0);

  $effect(() => {
    if (selected === undefined) return;
    const id = selected;
    queueMicrotask(() => document.querySelector(`[data-testid="group-rebalance"][data-id="${id}"]`)?.scrollIntoView?.({ block: 'center' }));
  });
</script>

{#snippet inner()}
  {#if eager}<div class="banner" data-testid="group-eager">{eagerPhrase(name, eager)}</div>{/if}
  <p class="muted small count" data-testid="group-rebalance-count">
    {tn('group.rebalanceList.count', rows.length)}{#if cut}<span data-testid="group-rebalance-cut"> · {t('group.rebalanceList.cut', { n: rows.length })}</span>{/if}
  </p>
  {#if going}
    {@const lagNow = going.since === undefined ? null : around(openSeries?.lag ?? null, going.since, Math.floor(clock() / 1000), 'max')}
    {@const readNow = going.since === undefined ? null : around(openSeries?.read ?? null, going.since, Math.floor(clock() / 1000), 'min')}
    <div class="line going" data-testid="group-rebalance-open">
      <b>{going.since === undefined ? t('group.band.openUnknown', { cause: going.cause }) : t('group.band.open', { since: timeOfDay(going.since), cause: going.cause })}</b>
      <span class="spacer"></span>
      <span class="eff small">
        {#if lagNow}<span data-testid="group-rebalance-open-lag">{t('group.rebalanceList.lag', { a: num(lagNow.before), b: num(lagNow.worst) })}</span>{/if}
        {#if readNow}<span data-testid="group-rebalance-open-read">{t('group.rebalanceList.read', { a: rate(readNow.before), b: rate(readNow.worst) })}</span>{/if}
      </span>
    </div>
  {/if}
  {#if items}
    {#each items as f (f.key)}
      {#if f.kind === 'rebalance'}
        {@const r = byId.get(`${f.e.ts_hi}:${f.e.id}`)}
        {#if r}{@render rbRow(r)}{/if}
      {:else if row}
        {@render row(f)}
      {/if}
    {:else}
      {#if !going}<p class="muted none" data-testid="group-rebalance-none">{t('group.noChange')}</p>{/if}
    {/each}
  {:else}
    {#each shown as r (r.e.id)}
      {@render rbRow(r)}
    {:else}
      {#if !going}<p class="muted none" data-testid="group-rebalance-none">{t('group.noChange')}</p>{/if}
    {/each}
  {/if}
{/snippet}
{#if bare}
  <div data-testid="group-rebalance-list">{@render inner()}</div>
{:else}
  <section class="panel zone" aria-label={t('group.view.rebalances')} data-testid="group-rebalance-list">
    <header>
      <h2>{t('group.view.rebalances')}</h2>
      <span class="muted small">{t('group.rebalanceList.help')}</span>
    </header>
    {@render inner()}
  </section>
{/if}

{#snippet rbRow(r: (typeof rows)[number])}
    {@const d = details[r.e.id]}
    {@const isOpen = opened.includes(r.e.id)}
    {@const mv = moved(d)}
    {@const lag = around(d?.lag ?? null, r.from, Math.floor(r.to / 1000), 'max')}
    {@const read = around(d?.read ?? null, r.from, Math.floor(r.to / 1000), 'min')}
    <article class="rb" data-testid="group-rebalance" data-id={r.e.id} data-exact={r.exact} data-open={isOpen} use:seen={r}>
      <button class="line" aria-expanded={isOpen} onclick={() => toggle(r.e.id)} data-testid="group-rebalance-toggle">
        <CurveIcon name="reassign" size={14} testid="group-fact-icon" />
        <span class="chev" class:on={isOpen}><Icon name="chevron" size={13} /></span>
        <span class="when mono">{when(r)}</span>
        <span class="took" data-testid="group-rebalance-took">{r.exact && r.dur > 0 ? t('group.rebalanceList.took', { d: duration(r.dur) }) : t('group.rebalanceList.unknownLength')}</span>
        {#if r.exact}
          {@const lead = rebalanceLeaderOf(r.e)}
          <span class="assign" data-testid="group-rebalance-assign" data-slow={lead.assignMs !== undefined && assignSlow(lead.assignMs)}>
            {lead.who ? t('group.rebalanceList.leader', { who: lead.host ? `${lead.who} (${lead.host})` : lead.who }) : t('group.rebalanceList.leaderUnknown')} ·
            {#if lead.assignMs !== undefined}<span class:slow={assignSlow(lead.assignMs)} use:tip={assignSlow(lead.assignMs) ? t('group.roles.assignSlow.tip') : undefined}>{t('group.rebalanceList.assign', { d: assignWords(lead.assignMs) })}</span>{:else}{t('group.rebalanceList.assignUnknown')}{/if}
          </span>
        {/if}
        <span class="cause">{rebalanceCause(r.e)}</span>
        {#if r.exact && typeof r.e.details.generation === 'number'}
          <span class="gen mono" data-testid="group-rebalance-generation">{typeof r.e.details.previous_generation === 'number' ? `${r.e.details.previous_generation} → ${r.e.details.generation}` : t('events.generation', { n: r.e.details.generation })}</span>
        {/if}
        <span class="moved" data-testid="group-rebalance-moved-count">{mv === null ? '…' : tn('group.rebalanceList.moved', mv.length)}</span>
        {#if r.exact}<span class="badge ok" data-testid="group-rebalance-exact" use:tip={t('group.rebalanceList.exactTip')}>{t('group.rebalanceList.exact')}</span>{/if}
        {#if !r.exact}<span class="badge warn" data-testid="group-rebalance-unseen" use:tip={t('group.rebalanceList.unseenTip')}>{t('group.rebalanceList.unseen', { s: MARGIN_S })}</span>{/if}
        <span class="spacer"></span>
        <span class="who muted small" data-testid="group-rebalance-counts">{t('group.rebalanceList.counts', { joined: count(r.e.details.joined), left: count(r.e.details.left) })}</span>
        <span class="eff small">
          {#if lag}<span data-testid="group-rebalance-lag">{t('group.rebalanceList.lag', { a: num(lag.before), b: num(lag.worst) })}{#if lag.later !== undefined} · {t('group.rebalanceList.later', { v: num(lag.later) })}{/if}</span>{/if}
          {#if read}<span data-testid="group-rebalance-read">{t('group.rebalanceList.read', { a: rate(read.before), b: rate(read.worst) })}{#if read.later !== undefined} · {t('group.rebalanceList.later', { v: rate(read.later) })}{/if}</span>{/if}
        </span>
        <span class="around">
          {#if d?.lag}
            <Spark cells={d.lag} from={Math.floor(r.to / 1000) - AROUND_S} step={(2 * AROUND_S) / COLS} w={110} h={22} testid="group-rebalance-spark" />
          {/if}
        </span>
      </button>
      {#if isOpen}
        <div class="body" data-testid="group-rebalance-body">
          <div class="cols">
            {#each [{ k: 'before', g: d?.before ?? null }, { k: 'after', g: d?.after ?? null }] as side (side.k)}
              <div class="members" data-testid={`group-rebalance-${side.k}`}>
                <h4>{t(side.k === 'before' ? 'group.rebalanceList.before' : 'group.rebalanceList.after')}</h4>
                {#each side.g?.group.members ?? [] as m (m.id)}
                  {@const other = side.k === 'before' ? d?.after : d?.before}
                  {@const gone = !label(other ?? null)(m.id)}
                  <p class:in={gone && side.k === 'after'} class:out={gone && side.k === 'before'} data-testid="group-rebalance-member">
                    <b>{m.client_id}</b> <span class="muted mono">{m.client_host.replace(/^\//, '')}</span>
                    {#if m.rack}<span class="muted small">· {t('group.rebalanceList.rack', { rack: m.rack })}</span>{/if}
                    {#if m.instance_id}<span class="muted small">· {t('group.rebalanceList.static', { id: m.instance_id })}</span>{/if}
                  </p>
                {:else}
                  <p class="muted small">{d ? t('group.rebalanceList.noMembers') : '…'}</p>
                {/each}
              </div>
            {/each}
          </div>
          {#if mv && mv.length}
            {@const byTopic = byTopicOf(mv)}
            <div class="diagram" data-testid="group-rebalance-diagram">
              <h4>{t('group.rebalanceList.movedTitle')}</h4>
              {#each byTopic as [tp, list] (tp)}
                {@const parts = (list ?? []).slice(0, SHOWN_PARTS)}
                {@const ids = [...new Set((list ?? []).flatMap((x) => [x.from, x.to]).filter((x): x is string => !!x))]}
                <div class="topic">
                  <span class="mono">{tp}</span>
                  <table>
                    <thead>
                      <tr><th></th>{#each parts as p (p.partition)}<th>P{p.partition}</th>{/each}</tr>
                    </thead>
                    <tbody>
                      {#each ids as id (id)}
                        <tr>
                          <th class="rowh">{d?.after?.group.members?.find((m) => m.id === id)?.client_id ?? d?.before?.group.members?.find((m) => m.id === id)?.client_id ?? id}</th>
                          {#each parts as p (p.partition)}
                            <td class:leaves={p.from === id} class:arrives={p.to === id} use:tip={p.from === id ? t('group.rebalanceList.leaves') : p.to === id ? t('group.rebalanceList.arrives') : undefined}></td>
                          {/each}
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                  {#if (list?.length ?? 0) > SHOWN_PARTS}<span class="muted small">{t('group.rebalanceList.moreParts', { n: (list?.length ?? 0) - SHOWN_PARTS })}</span>{/if}
                </div>
              {/each}
            </div>
          {:else if mv}
            <p class="muted small" data-testid="group-rebalance-nomove">{t('group.rebalanceList.nothingMoved')}</p>
          {/if}
          <p class="facts small">
            {#if r.e.details.protocol}<span data-testid="group-rebalance-protocol"><b>{t('group.rebalanceList.protocol')}</b> : {r.e.details.protocol}</span>{/if}
            <span><b>{t('group.rebalanceList.members')}</b> : {num(typeof r.e.details.members === 'number' ? r.e.details.members : (d?.after?.group.members?.length ?? 0))}</span>
          </p>
          <p class="gos">
            <a href={historyHref} data-testid="group-rebalance-history">{t('group.rebalanceList.history')}</a>
            <a href={flowHref(r.to)} data-testid="group-rebalance-flow"><Icon name="flows" size={13} /> {t('group.rebalanceList.flow')}</a>
          </p>
        </div>
      {/if}
    </article>
{/snippet}

<style>
  .rb {
    border-bottom: 1px solid var(--tile-border);
  }
  .line {
    all: unset;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    width: 100%;
    padding: var(--s1) var(--s1);
    cursor: pointer;
    font-size: var(--t1);
  }
  .line.going {
    cursor: default;
    color: var(--warn-ink);
  }
  .line:hover:not(.going) {
    background: var(--layer);
  }
  .chev {
    display: inline-flex;
    transition: transform 160ms var(--ease);
  }
  .chev.on {
    transform: rotate(90deg);
  }
  .when {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .took,
  .gen,
  .moved {
    font-variant-numeric: tabular-nums;
  }
  .took {
    color: var(--muted);
  }
  .eff {
    display: inline-flex;
    flex-direction: column;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .around {
    display: inline-flex;
    min-width: 110px;
    min-height: 22px;
  }
  .body {
    display: grid;
    gap: var(--s2);
    padding: var(--s1) var(--s1) var(--s3) var(--s5);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(20rem, 1fr));
    gap: var(--s2) var(--s4);
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 600;
  }
  .members p {
    margin: 0;
    font-size: var(--t1);
  }
  .members p.in b {
    color: var(--ok-ink);
  }
  .members p.out b {
    color: var(--bad-ink);
    text-decoration: line-through;
  }
  .topic {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s1);
    font-size: var(--t1);
  }
  table {
    border-collapse: separate;
    border-spacing: 2px;
    width: max-content;
  }
  th {
    font-weight: 500;
    font-size: var(--t1);
    color: var(--muted);
    text-align: center;
  }
  th.rowh {
    text-align: right;
    padding-right: var(--s1);
    white-space: nowrap;
  }
  td {
    width: 1.1rem;
    height: 1rem;
    border-radius: var(--r1);
    background: var(--layer);
  }
  td.leaves {
    background: var(--warn);
  }
  td.arrives {
    background: var(--role-leader, #3b82f6);
  }
  .facts {
    display: flex;
    gap: var(--s1) var(--s5);
    margin: 0;
  }
  .gos {
    display: flex;
    gap: var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  .gos a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .assign {
    font-size: var(--t1);
    color: var(--muted);
  }
  .assign .slow {
    color: var(--warn-ink);
    font-weight: 600;
    text-decoration: underline dotted;
    text-underline-offset: 2px;
  }
</style>
