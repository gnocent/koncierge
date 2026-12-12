<script lang="ts">
  // The flow as a table of its pairs (a topic or a family read by a group): the last view of the switch (rule 12). Each row carries
  // its lag as a bar and its slope as an arrow (rule 17); the topics nobody reads close the list. A click on a row chooses its node.
  import type { Flow, FlowNode } from '../lib/api';
  import StatePill from './frame/StatePill.svelte';
  import type { Niveau } from '../lib/frame.svelte';
  import { ARROWS } from '../lib/lagtrend';
  import { netPct } from '../lib/lagtrendText';
  import { rateWords } from '../lib/flow';
  import { duration, num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';

  let {
    flow,
    selected = null,
    onselect,
    items = $bindable([]),
  }: {
    flow: Flow;
    selected?: FlowNode | null;
    onselect?: (n: FlowNode) => void;
    /** The rows as they are listed (sorted), plain, for the export of the list. */
    items?: Record<string, unknown>[];
  } = $props();

  type Col = 'topic' | 'producers' | 'produced' | 'group' | 'read' | 'lag' | 'time' | 'state';
  interface Row {
    key: string;
    topic: FlowNode;
    group?: FlowNode;
    producers?: number;
    produced: number;
    read?: number;
    lag?: number;
    delay?: number;
    trend?: 'rising' | 'stable' | 'falling';
    pct?: number;
    niveau: Niveau;
  }
  const COLS: Col[] = ['topic', 'producers', 'produced', 'group', 'read', 'lag', 'time', 'state'];
  const NUM: Col[] = ['producers', 'produced', 'read', 'lag', 'time'];
  const RANK: Record<Niveau, number> = { bad: 3, warn: 2, ok: 1, mute: 0 };

  let sort = $state<Col>('state');
  let down = $state(true);

  const rows = $derived.by<Row[]>(() => {
    const topics = new Map([...(flow.scope ?? []), ...(flow.topics ?? [])].map((n) => [n.id, n]));
    const groups = new Map((flow.groups ?? []).map((n) => [n.id, n]));
    // The producers are counted for the whole stage: only a zoom on one topic tells them for it.
    const prod = flow.level === 'topic' ? (flow.producers ?? []).reduce((n, p) => n + (p.uncounted ? 0 : p.count), 0) : undefined;
    const out: Row[] = [];
    const read = new Set<string>();
    for (const l of flow.links ?? []) {
      if (l.kind !== 'read') continue;
      const topic = topics.get(l.source);
      const group = groups.get(l.target);
      if (!topic || !group) continue;
      read.add(topic.id);
      out.push({
        key: `${l.source}>${l.target}`,
        topic,
        group,
        producers: prod,
        produced: topic.rate,
        read: l.rate,
        lag: group.lag_unknown ? undefined : l.lag,
        delay: l.delay,
        trend: l.catchup?.trend,
        pct: l.catchup?.net_pct,
        niveau: l.state === '' ? 'mute' : l.state,
      });
    }
    for (const topic of topics.values()) {
      if (!read.has(topic.id) && topic.readers === 0) out.push({ key: topic.id, topic, producers: prod, produced: topic.rate, niveau: 'warn' });
    }
    return out;
  });

  const value = (r: Row, c: Col): string | number => {
    switch (c) {
      case 'topic': return r.topic.name;
      case 'producers': return r.producers ?? -1;
      case 'produced': return r.produced;
      case 'group': return r.group?.name ?? '';
      case 'read': return r.read ?? -1;
      case 'lag': return r.lag ?? -1;
      case 'time': return r.delay ?? -1;
      case 'state': return RANK[r.niveau] * 1e12 + (r.lag ?? 0);
    }
  };
  const sorted = $derived(
    [...rows].sort((a, b) => {
      const x = value(a, sort);
      const y = value(b, sort);
      const d = typeof x === 'string' || typeof y === 'string' ? String(x).localeCompare(String(y)) : x - y;
      return (down ? -d : d) || a.key.localeCompare(b.key);
    }),
  );
  $effect(() => {
    items = sorted.map((r) => ({
      topic: r.topic.name,
      producers: r.producers ?? null,
      produced: r.produced,
      group: r.group?.name ?? null,
      read: r.read ?? null,
      lag: r.lag ?? null,
      delay: r.delay ?? null,
      state: r.niveau,
    }));
  });
  const worst = $derived(Math.max(1, ...rows.map((r) => r.lag ?? 0)));

  function sortBy(c: Col) {
    if (sort === c) down = !down;
    else {
      sort = c;
      down = NUM.includes(c) || c === 'state';
    }
  }
  const nodeOf = (r: Row) => r.group ?? r.topic;
  const stateWords = (n: Niveau) => t(`flow.list.${n}` as Key);
  const arrow = (r: Row) => (r.trend ? `${ARROWS[r.trend]}${r.pct !== undefined ? ` ${netPct(r.pct)}` : ''}` : '');
</script>

{#if sorted.length === 0}
  <p class="muted" data-testid="flow-list-empty">{t('flow.list.empty')}</p>
{:else}
  <div class="scroll">
    <table data-testid="flow-list" aria-label={t('flow.list.label')}>
      <thead>
        <tr>
          {#each COLS as c (c)}
            <th class:num={NUM.includes(c)} aria-sort={sort === c ? (down ? 'descending' : 'ascending') : undefined}>
              <button type="button" onclick={() => sortBy(c)} aria-label={t('flow.list.sort', { col: t(`flow.list.${c}` as Key) })} data-testid={`flow-list-sort-${c}`}>
                {t(`flow.list.${c}` as Key)}{#if sort === c}<span aria-hidden="true">{down ? ' ↓' : ' ↑'}</span>{/if}
              </button>
            </th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each sorted as r (r.key)}
          <tr
            class:chosen={selected?.id === nodeOf(r).id}
            tabindex="0"
            data-testid={`flow-list-row-${r.key}`}
            onclick={() => onselect?.(nodeOf(r))}
            onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onselect?.(nodeOf(r)))}
          >
            <td class="name" title={r.topic.name}>{r.topic.name}</td>
            <td class="num">{r.producers === undefined ? '—' : num(r.producers)}</td>
            <td class="num">{rateWords(r.produced)}</td>
            {#if r.group}
              <td class="name" title={r.group.name}>{r.group.name}</td>
              <td class="num">{rateWords(r.read ?? 0)}</td>
              <td class="num">
<div class="lag">
                {#if r.lag === undefined}—{:else}
                  <span class="bar" aria-hidden="true"><i class={r.niveau} style:width={`${Math.max(r.lag > 0 ? 4 : 0, (r.lag / worst) * 100)}%`}></i></span>
                  <span class="figure">{num(r.lag)}</span>
                  {#if arrow(r)}<span class="slope {r.trend}">{arrow(r)}</span>{/if}
                {/if}
</div>
              </td>
              <td class="num">{r.delay === undefined ? '—' : duration(r.delay * 1000)}</td>
            {:else}
              <td class="muted" colspan="4">{t('flow.list.noReader')}</td>
            {/if}
            <td><StatePill niveau={r.niveau} texte={stateWords(r.niveau)} testid={`flow-list-state-${r.key}`} /></td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .scroll {
    overflow: auto;
    max-height: 100%;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--t2);
  }
  th,
  td {
    padding: var(--s1) var(--s2);
    text-align: left;
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  th button {
    all: unset;
    cursor: pointer;
    font-weight: 600;
    font-size: var(--t1);
    color: var(--muted);
  }
  th button:focus-visible {
    outline: 2px solid var(--accent);
    border-radius: var(--r1);
  }
  .name {
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  tbody tr {
    cursor: pointer;
  }
  tbody tr:hover,
  tr.chosen {
    background: var(--layer);
  }
  .lag {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: var(--s2);
  }
  .bar {
    display: inline-block;
    width: 5rem;
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--muted);
  }
  .bar i.warn {
    background: var(--warn);
  }
  .bar i.bad {
    background: var(--bad);
  }
  .bar i.ok {
    background: var(--ok);
  }
  .slope {
    font-size: var(--t1);
    color: var(--muted);
  }
  .slope.rising {
    color: var(--bad);
  }
  .slope.falling {
    color: var(--ok);
  }
</style>
