<script lang="ts">
  // The table of the Partitions tab of a topic: the same partitions as the drawing, a line each, their state in words. A large topic
  // shows those to look at first, sixty lines, the others on demand.
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { elrSay } from '../../../lib/elr';
  import { bytes, num } from '../../../lib/format';
  import { TINTS, rackTint } from '../../../lib/groupDraw';
  import { DASH, list, per } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { LOST_GROUP } from './facts';
  import type { PartsFacts, PartsPartition, WeightKey } from './facts';
  import { table, type Col, type Line } from './table';
  import { brokersSaid } from './top';

  let {
    facts,
    rows,
    weight,
    minIsr,
    chosen,
    onpick,
    href,
  }: {
    facts: PartsFacts;
    /** The partitions the filters keep. */
    rows: PartsPartition[];
    weight: WeightKey;
    minIsr: number;
    chosen: number | null;
    onpick: (partition: number) => void;
    /** The messages of a partition, from an offset. */
    href: (partition: number, offset: number) => string;
  } = $props();

  let sort = $state<Col | null>(null);
  let down = $state(true);
  let all = $state(false);
  const shown = $derived(table(facts, { rows, sort, down, all }));

  const names = $derived(facts.racks.map((r) => r.name).filter((n) => n && n !== LOST_GROUP));
  const rackOf = $derived(new Map(facts.brokers.map((b) => [b.id, b.rack])));
  const colour = (id: number) => TINTS[rackTint(rackOf.get(id), names)];
  const most = $derived({
    size: Math.max(0, ...facts.partitions.map((p) => p.weight.size ?? 0)),
    produced: Math.max(0, ...facts.partitions.map((p) => p.weight.produced ?? 0)),
  });
  const bar = (v: number, top: number) => (top > 0 ? Math.max(2, (100 * v) / top) : 0);

  function stateText({ p, state }: Line): string {
    if (state === 'off') return p.last.length ? t(p.last.length === 1 ? 'tparts.table.state.offSafe.one' : 'tparts.table.state.offSafe.other', { brokers: brokersSaid(p.last, { t, tn }) }) : t('tparts.table.state.offLost');
    if (state === 'behind') return t('tparts.table.state.behind', { ids: list(p.behind.map(String)) });
    if (state === 'away') return t('tparts.table.state.away', { id: p.preferred! });
    if (state === 'coming') return t('tparts.table.state.coming', { ids: list(p.adding!.map(String)) });
    return t(`tparts.table.state.${state}` as Key);
  }
  const tone = (l: Line) => (l.state === 'off' || l.state === 'behind' ? 'bad' : l.state === 'late' ? (l.p.late!.level === 'bad' ? 'bad' : 'warn') : l.state === 'heavy' || l.state === 'away' ? 'warn' : l.state === 'healthy' ? 'ok' : '');

  /** Null for an empty partition or one without leader: there is nothing to open. */
  const edge = (p: PartsPartition, which: 'start' | 'end') => {
    if (p.leader < 0 || p.start === undefined || p.end === undefined || p.start >= p.end) return null;
    const offset = which === 'start' ? p.start : p.end - 1;
    return { offset, href: href(p.id, offset) };
  };

  const columns = $derived(
    (
      [
        ['partition', true, idCell],
        ['state', false, stateCell],
        ['leader', false, leaderCell],
        ['copies', false, copiesCell],
        ['size', false, sizeCell],
        ['produced', false, producedCell],
        ['lag', true, lagCell],
        ['start', true, startCell],
        ['end', true, endCell],
      ] as const
    ).map(([id, numeric, cell]): Column<Line> => ({ id, label: t(`tparts.table.col.${id}` as Key), sort: id === 'copies' ? undefined : id, sortTestid: `topic-parts-sort-${id}`, num: numeric, text: () => '', cell: cell as Column<Line>['cell'] })),
  );
</script>

{#snippet idCell(l: Line)}<b>{l.p.id}</b>{/snippet}
{#snippet stateCell(l: Line)}
  {@const say = elrSay(l.p, minIsr)}
  <span class={tone(l)} class:strong={l.state === 'off'}>{stateText(l)}</span>
  {#if l.p.rule}<span class="bad" use:tip={t(`partitions.ruleTip.${l.p.rule}` as Key)} data-testid={`partition-rule-${l.p.id}`}>{' · '}{t('partitions.rule')}</span>{/if}
  {#if say}<div class="say" class:bad={l.p.leader < 0} class:hard={say.hard} data-testid={`partition-say-${l.p.id}`}>{say.text}</div>{/if}
{/snippet}
{#snippet leaderCell(l: Line)}
  {#if l.p.off}<span class="muted">{t('tparts.detail.none')}</span>{:else}<b style:color={colour(l.p.leader)}>{l.p.leader}</b> <span class="muted">{rackOf.get(l.p.leader)}</span>{/if}
{/snippet}
{#snippet copiesCell(l: Line)}
  {#each l.p.replicas.filter((b) => b !== l.p.leader) as b, i (b)}{i ? ', ' : ''}<b style:color={colour(b)}>{b}</b>{/each}
{/snippet}
{#snippet weightBar(v: number | null, top: number, text: string, hot: boolean)}
  {#if v === null}
    <span class="muted">{t('tparts.top.notMeasured')}</span>
  {:else}
    <span class="meter" class:hot><i style:width="{bar(v, top)}%"></i></span>
    <span class="said">{text}</span>
  {/if}
{/snippet}
{#snippet sizeCell(l: Line)}
  <span data-testid={`partition-size-${l.p.id}`}>{@render weightBar(l.p.weight.size, most.size, bytes(l.p.weight.size), facts.heavy.size.includes(l.p))}</span>
{/snippet}
{#snippet producedCell(l: Line)}
  <span data-testid={`partition-rate-${l.p.id}`}>{@render weightBar(l.p.weight.produced, most.produced, per(l.p.weight.produced ?? 0), facts.heavy.produced.includes(l.p))}</span>
{/snippet}
{#snippet lagCell(l: Line)}
  {#if l.p.weight.lag === null}<span class="muted">{DASH}</span>{:else}<span class={l.p.late ? (l.p.late.level === 'bad' ? 'bad strong' : 'warn strong') : ''}>{num(l.p.weight.lag)}</span>{/if}
{/snippet}
{#snippet offsetCell(p: PartsPartition, which: 'start' | 'end')}
  {@const to = edge(p, which)}
  {#if to}<a class="offset" href={to.href} use:tip={t(which === 'start' ? 'partitions.startLink' : 'partitions.endLink', { n: num(to.offset) })} data-testid={`partition-${which}-${p.id}`}>{num(p[which])}&nbsp;↗</a>{:else}{num(p[which])}{/if}
  {#if which === 'end' && p.start !== undefined && p.start === p.end}<span class="muted" data-testid={`partition-empty-${p.id}`}> {t('partitions.empty')}</span>{/if}
{/snippet}
{#snippet startCell(l: Line)}{@render offsetCell(l.p, 'start')}{/snippet}
{#snippet endCell(l: Line)}{@render offsetCell(l.p, 'end')}{/snippet}

{#snippet name(l: Line)}{@render idCell(l)}{/snippet}

<div class="table">
  <DataTable
    {columns}
    rows={shown.lines}
    cle={(l) => String(l.p.id)}
    {name}
    sort={sort ?? (facts.many ? 'state' : 'partition')}
    down={sort ? down : facts.many}
    onsort={(k, d) => ((sort = k as Col), (down = d))}
    testid="topic-parts-table"
    rowAttrs={(l) => ({ 'data-testid': `partition-row-${l.p.id}` })}
    choisi={chosen === null ? undefined : String(chosen)}
    onchoisi={(k) => onpick(Number(k))}
  />
  {#if shown.others}
    <p class="others">
      <button type="button" onclick={() => (all = true)} data-testid="partitions-show-all">{tn('tparts.table.more', shown.others)}</button>
    </p>
  {/if}
</div>

<style>
  .offset {
    color: inherit;
  }
  .offset:hover {
    text-decoration: underline;
  }
  .table {
    min-width: 0;
    padding: 0 var(--s3);
  }
  /* The first column is a number, not a name: it takes no more room than the others. */
  .table :global(table.dense td:first-child) {
    width: auto;
    min-width: 0;
    text-align: right;
    word-break: normal;
  }
  .table :global(table.dense) {
    width: 100%;
  }
  .table :global(table.dense td) {
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .strong {
    font-weight: 600;
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
  .say {
    max-width: 22rem;
    white-space: normal;
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .say.bad {
    color: var(--bad-ink);
  }
  .meter {
    display: inline-block;
    width: 56px;
    height: 9px;
    margin-right: var(--s2);
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--surface-2, var(--border));
  }
  .meter i {
    display: block;
    height: 100%;
    background: linear-gradient(color-mix(in srgb, var(--series-1) 22%, var(--surface)), color-mix(in srgb, var(--series-1) 48%, var(--surface)));
  }
  .meter.hot i {
    background: linear-gradient(color-mix(in srgb, var(--warn) 25%, var(--surface)), color-mix(in srgb, var(--warn) 60%, var(--surface)));
  }
  .others {
    margin: var(--s2) 0;
    text-align: center;
  }
  .table :global(.say.hard) {
    padding-left: var(--s2);
    border-left: 4px solid var(--bad);
    font-weight: 600;
  }
</style>
