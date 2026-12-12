<script lang="ts">
  // The plan of a reset, partition by partition: where each one stands, where the plan sends it, and a bar that goes left for the
  // messages read again and right for those skipped (square root of the count, so that small gaps stay visible). A row says what is
  // worth saying about it (brought back to the start of the log, the blocked partition, one that moves forward when going back was
  // asked). Beyond FOLD rows the table keeps the rows that say something and sums up the others, which a button unfolds.
  import { totals } from '../lib/actions';
  import type { OffsetChange } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import PlanExport from './PlanExport.svelte';

  let {
    cluster = '',
    group,
    changes,
    total,
    bounded = new Set<string>(),
    stuck = new Set<string>(),
    machines = new Map<number, string>(),
    asked,
    aheadSay = '',
    draft,
    proposal = new Map<string, number>(),
    stale = false,
    onedit,
    onrevert,
  }: {
    /** The cluster of the group: the file holds the positions it holds. */
    cluster?: string;
    /** The group of the plan: the exported file bears its name; without it no export is offered. */
    group?: string;
    changes: OffsetChange[];
    /** All the changes, when `changes` shows only the first ones. */
    total?: number;
    /** `topic/partition` of the rows that a step back brought to the start of the log. */
    bounded?: Set<string>;
    /** `topic/partition` of the partitions the group no longer moves on. */
    stuck?: Set<string>;
    /** The machine that holds each partition, when the plan is on one topic. */
    machines?: Map<number, string>;
    /** The count of messages asked, to say how many a bounded row reads. */
    asked?: number;
    /** What a row that moves forward says, when going back was asked (the form knows; empty otherwise). */
    aheadSay?: string;
    /** The new positions typed by hand, by `topic/partition`: with it, the new position of a row is a field. */
    draft?: Record<string, string>;
    /** What the plan proposed before any hand, by `topic/partition`: what a row goes back to. */
    proposal?: Map<string, number>;
    /** The draft says something that the preview shown does not: the preview is to be made again. */
    stale?: boolean;
    onedit?: (key: string, text: string) => void;
    onrevert?: (key: string) => void;
  } = $props();

  /** Beyond this many rows the table is folded; it keeps the rows that say something, and at least KEEP rows. */
  const FOLD = 8;
  const KEEP = 4;

  const key = (c: OffsetChange) => `${c.topic}/${c.partition}`;
  // What the file holds: the plan as the table shows it, the positions typed by hand in place of those proposed.
  const exported = $derived(changes.map((c) => (draft && /^\d+$/.test(draft[key(c)]?.trim() ?? '') ? { ...c, new: Number(draft[key(c)].trim()) } : c)));
  const topics = $derived(new Set(changes.map((c) => c.topic)));
  const sums = $derived(totals(changes));
  const reach = $derived(Math.max(1, ...changes.map((c) => (c.old < 0 || c.new < 0 ? 0 : Math.abs(c.new - c.old)))));
  const ordered = $derived([...changes].sort((a, b) => a.topic.localeCompare(b.topic) || a.partition - b.partition));

  /** What a row says: codes in the order of their weight. */
  const typed = (c: OffsetChange) => draft?.[key(c)];
  const invalid = (c: OffsetChange) => {
    const x = typed(c);
    return x !== undefined && !/^\d+$/.test(x.trim());
  };
  /** Edited by hand: a whole number that is not what the plan proposed. */
  const edited = (c: OffsetChange) => {
    const x = typed(c)?.trim();
    return x !== undefined && /^\d+$/.test(x) && proposal.has(key(c)) && Number(x) !== proposal.get(key(c));
  };
  function marks(c: OffsetChange): string[] {
    const out: string[] = [];
    if (edited(c)) out.push('edited');
    if (stuck.has(key(c))) out.push('stuck');
    if (bounded.has(key(c))) out.push('bounded');
    if (aheadSay && c.old >= 0 && c.new > c.old) out.push('ahead');
    if (c.old < 0) out.push('created');
    return out;
  }

  let open = $state(false);
  const folded = $derived(ordered.length > FOLD);
  const said = $derived(ordered.filter((c) => marks(c).length));
  const kept = $derived.by(() => {
    if (!folded || open) return ordered;
    const keep = new Set(said.slice(0, FOLD).map(key));
    for (const c of ordered) if (keep.size < KEEP) keep.add(key(c));
    return ordered.filter((c) => keep.has(key(c)));
  });
  const rest = $derived(ordered.filter((c) => !kept.includes(c)));
  // The words about the rows that are not shown: how much they read or skip.
  const restSay = $derived.by(() => {
    if (!rest.length) return '';
    const moves = rest.map((c) => (c.old < 0 || c.new < 0 ? 0 : c.new - c.old));
    const [lo, hi] = [Math.min(...moves), Math.max(...moves)];
    if (lo === 0 && hi === 0) return t('action.table.rest.same', { n: num(rest.length) });
    const back = rest.map((c) => Math.max(0, c.old - c.new));
    if (hi <= 0) {
      const [a, b] = [Math.min(...back), Math.max(...back)];
      return a === b ? t('action.table.rest.back.same', { n: num(rest.length), count: num(a) }) : t('action.table.rest.back.range', { n: num(rest.length), from: num(a), to: num(b) });
    }
    return t('action.table.rest.mixed', { n: num(rest.length) });
  });

  const side = (c: OffsetChange) => (c.old < 0 || c.new < 0 ? 0 : c.new - c.old);
  const width = (n: number) => `${Math.round((Math.sqrt(Math.abs(n)) / Math.sqrt(reach)) * 100)}%`;
  const at = (n: number) => (n < 0 ? '—' : num(n));
  const markText = (c: OffsetChange, m: string) => {
    if (m === 'bounded') return asked ? t('action.table.mark.bounded.asked', { read: num(c.old - c.new), asked: num(asked) }) : t('action.table.mark.bounded');
    if (m === 'edited') return t('action.table.mark.edited');
    return t(`action.table.mark.${m}` as 'action.table.mark.stuck', { say: aheadSay });
  };
</script>

<div class="plan" data-testid="plan-table">
  <p class="sum" data-testid="plan-table-summary">
    <strong>{tn('unit.partitions', total ?? changes.length)}</strong>
    <span>· {tn('action.moves.replayed', sums.replayed)}</span>
    <span>· {tn('action.moves.skipped', sums.skipped)}</span>
    {#if group && cluster}<PlanExport {cluster} {group} changes={exported} {total} />{/if}
  </p>
  {#if total && total > changes.length}<p class="muted small" data-testid="plan-table-total">{t('action.moves.others', { n: num(total - changes.length) })}</p>{/if}
  <p class="key" aria-hidden="true">
    <span><i class="back"></i>{t('action.moves.behind')}</span>
    <span><i class="fwd"></i>{t('action.moves.ahead')}</span>
    <span class="muted">{t('action.table.sqrt')}</span>
  </p>
  {#if stale}<p class="note" data-testid="plan-table-stale">{t('action.table.stale')}</p>{/if}
  <div class="scroll">
    <table class="data dense">
      <thead>
        <tr>
          {#if topics.size > 1}<th>{t('action.table.topic')}</th>{/if}
          <th class="num">{t('messages.partition')}</th>
          {#if machines.size}<th>{t('action.table.machine')}</th>{/if}
          <th class="num">{t('action.table.now')}</th>
          <th class="num">{t('action.table.new')}</th>
          <th>{t('action.table.bar')}</th>
        </tr>
      </thead>
      <tbody>
        {#each kept as c (key(c))}
          {@const m = marks(c)}
          {@const d = side(c)}
          <tr data-testid="plan-table-row" data-topic={c.topic} data-partition={c.partition} data-old={c.old} data-new={c.new} data-marks={m.join(' ')}>
            {#if topics.size > 1}<td class="who">{c.topic}</td>{/if}
            <td class="num">{c.partition}</td>
            {#if machines.size}<td class="who">{machines.get(c.partition) ?? ''}</td>{/if}
            <td class="num mono">{at(c.old)}</td>
            <td class="num mono strong">
              {#if draft}
                <input
                  class="pos mono"
                  type="text"
                  inputmode="numeric"
                  autocomplete="off"
                  spellcheck="false"
                  aria-label={t('action.table.edit', { partition: c.partition })}
                  aria-invalid={invalid(c)}
                  value={typed(c) ?? String(c.new)}
                  oninput={(e) => onedit?.(key(c), e.currentTarget.value)}
                  data-testid="plan-table-input" />
              {:else}{at(c.new)}{/if}
            </td>
            <td class="barcell">
              <span class="bar" aria-hidden="true">
                <span class="half l">{#if d < 0}<i class="back" style:width={width(d)}></i>{/if}</span>
                <span class="half r">{#if d > 0}<i class="fwd" style:width={width(d)}></i>{/if}</span>
              </span>
              <span class="mono small count" data-testid="plan-table-count">{d < 0 ? tn('action.moves.replayed', -d) : d > 0 ? tn('action.moves.skipped', d) : ''}</span>
              {#each m as code (code)}
                <span class="mark {code}" data-testid="plan-table-mark" data-mark={code}>
                  {markText(c, code)}
                  {#if code === 'edited'}<button type="button" class="link" onclick={() => onrevert?.(key(c))} data-testid="plan-table-revert">{t('action.table.revert', { n: num(proposal.get(key(c)) ?? 0) })}</button>{/if}
                </span>
              {/each}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {#if folded && rest.length}
    <p class="muted rest" data-testid="plan-table-rest">{restSay} <button type="button" class="link" onclick={() => (open = true)} data-testid="plan-table-more">{t('action.table.more', { n: num(rest.length) })}</button></p>
  {:else if folded && open}
    <p class="rest"><button type="button" class="link" onclick={() => (open = false)} data-testid="plan-table-less">{t('action.table.less')}</button></p>
  {/if}
</div>

<style>
  .plan {
    flex: 1 1 100%;
    min-width: 0;
    display: grid;
    gap: var(--s1);
  }
  .sum {
    margin: 0;
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key i {
    display: inline-block;
    width: 1.3rem;
    height: 0.7rem;
    border-radius: var(--r1);
  }
  .back {
    background: color-mix(in srgb, var(--accent) 40%, transparent);
    outline: 1px solid var(--tile-border);
  }
  .fwd {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 45%, transparent) 0 4px, transparent 4px 8px);
    outline: 1px solid var(--tile-border);
  }
  .scroll {
    overflow-x: auto;
    min-width: 0;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .strong {
    font-weight: 600;
  }
  .who {
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .barcell {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 18rem;
  }
  .bar {
    display: inline-flex;
    width: 9rem;
    height: 0.8rem;
    flex: none;
    border-left: 1px solid var(--tile-border);
    border-right: 1px solid var(--tile-border);
  }
  .half {
    flex: 1 1 50%;
    display: flex;
    height: 100%;
  }
  .half.l {
    justify-content: flex-end;
    border-right: 1px solid var(--text);
  }
  .half i {
    display: block;
    height: 100%;
    outline: none;
  }
  .count {
    min-width: 6.5rem;
    color: var(--muted);
  }
  .mark {
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .mark.stuck {
    color: var(--bad, var(--warn-ink));
    font-weight: 600;
  }
  .pos {
    width: 8.5rem;
    text-align: right;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    padding: 0 var(--s1);
  }
  .note {
    margin: 0;
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .rest {
    margin: 0;
    font-size: var(--t1);
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    text-decoration: underline;
  }
</style>
