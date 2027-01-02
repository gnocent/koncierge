<script lang="ts">
  // The requests in lanes, by kind or by requester. A request that waits sits at its deadline on the next 24 hours; closed ones follow each other.
  import CurveIcon from '../CurveIcon.svelte';
  import Blocks from '../Blocks.svelte';
  import { kindPicto } from '../../pages/approvals/picto';
  import { lot, sorted, spread, tally, type Sort } from '../../pages/approvals/lanes';
  import { targetOf } from '../../pages/approvals/shape';
  import { num } from '../../lib/format';
  import type { ApprovalCheck, ApprovalRequest } from '../../lib/api';
  import { hour, span } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let {
    requests,
    all,
    people = false,
    keyOf,
    label,
    word,
    checks,
    complete,
    opened,
    now,
    href,
    onlane,
  }: {
    requests: ApprovalRequest[];
    /** Every request read, whatever the state shown: what the pile of a lane counts. */
    all: ApprovalRequest[];
    /** The lanes are those of the requesters. */
    people?: boolean;
    keyOf: (r: ApprovalRequest) => string;
    label: (key: string) => string;
    /** The words of the action of a request. */
    word: (r: ApprovalRequest) => string;
    checks: Record<number, ApprovalCheck | undefined>;
    /** `all` holds every request of the cluster: only then is a count of decisions said. */
    complete: boolean;
    opened?: number;
    now: number;
    href: (id: number) => string;
    /** A click on the name of a lane narrows the screen to it. */
    onlane: (key: string) => void;
  } = $props();

  const DAY = 86_400_000;
  let width = $state(0);
  let by = $state<Sort>('due');
  const sorts = $derived((['due', 'created', 'author'] as const).map((value) => ({ value, text: t(`aps.sort.${value}`) })));
  const stateWord = (s: string) => tk(`approval.badge.${s}`, {}, s).toLowerCase();
  const pileTip = (p: ReturnType<typeof tally>) => [...p.stack.map((s) => `${num(s.n)} · ${stateWord(s.state)}`), ...(p.destructive ? [tn('aps.pile.destructive', p.destructive, { n: num(p.destructive) })] : [])].join(', ');
  const lanes = $derived.by(() => {
    const m = new Map<string, ApprovalRequest[]>();
    for (const r of requests) m.set(keyOf(r), [...(m.get(keyOf(r)) ?? []), r]);
    return [...m]
      .sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))
      .map(([key, list]) => {
        const order = sorted(list, by);
        const spots = order.map((r) => ({ x: (Math.max(0, r.expires - now) / DAY) * width, w: Math.min(236, r.target.length * 7.5 + (lot(r) ? 96 : 44)) }));
        const at = width && by === 'due' && order.every((r) => r.state === 'pending') ? spread(spots, width) : null;
        const pile = tally(all, (r) => keyOf(r) === key, people ? key : undefined);
        return { key, pile, chips: order.map((r, i) => ({ r, x: at?.[i], w: spots[i].w })), placed: !!at };
      });
  });
  const placed = $derived(lanes.some((l) => l.placed));
</script>

<div class="lanes" data-testid="approvals-kinds">
  <div class="sorts"><Blocks label={t('aps.sort')} choices={sorts} value={by} onchange={(v) => (by = v)} name="approvals-sort" /></div>
  {#each lanes as l (l.key)}
    <div class="lane">
      <div class="head">
        <button type="button" class="name" data-testid={`approvals-lane-${l.key}`} data-count={l.chips.length} onclick={() => onlane(l.key)} use:tip={label(l.key)}>{#if !people}<CurveIcon name={kindPicto(l.key)} size={16} />{/if}<span>{label(l.key)}</span><b>{l.chips.length}</b></button>
        <span class="pile" role="img" aria-label={pileTip(l.pile)} data-testid="approvals-kinds-stack" use:tip={pileTip(l.pile)}>
          {#each l.pile.stack as x (x.state)}<i class={x.state} style:flex-grow={x.n}></i>{/each}
        </span>
        {#if people && complete}<span class="decided" data-testid="approvals-lane-decided">{tn('aps.decided', l.pile.decided, { n: num(l.pile.decided) })}</span>{/if}
      </div>
      <div class="track" class:placed={l.placed}>
        {#each l.chips as c (c.r.id)}
          {@const bulk = lot(c.r)}
          <a class="chip" class:on={c.r.id === opened} class:blocked={checks[c.r.id] === 'blocked'} href={href(c.r.id)} style={c.x === undefined ? undefined : `left: ${c.x}px; width: ${c.w}px`} use:tip={`${word(c.r)} · ${targetOf(c.r)}${c.r.state === 'pending' ? ` · ${span(Math.max(0, c.r.expires - now) / 1000)}` : ''}${bulk ? ` · ${t('approval.bulk.done')} ${num(bulk.done)} · ${t('approval.bulk.refused')} ${num(bulk.refused)} · ${t('approval.bulk.failed')} ${num(bulk.failed)}` : ''}`}>
            <CurveIcon name={kindPicto(c.r.kind)} size={16} />
            <span>{targetOf(c.r)}</span>
            {#if bulk}<b class="lot" class:deny={bulk.refused + bulk.failed} data-testid="approvals-bulk-chip">{num(bulk.done)}/{num(bulk.done + bulk.refused + bulk.failed)}</b>{/if}
          </a>
        {/each}
      </div>
    </div>
  {/each}
  <div class="axis" aria-hidden="true">
    <span></span>
    <span class="ticks" bind:clientWidth={width}>
      {#if placed}
        {#each [0, 6, 12, 18] as h (h)}<i style="left: {(h / 24) * 100}%">{h ? hour((now + h * 3_600_000) / 1000) : t('approval.fr.now')}</i>{/each}
      {/if}
    </span>
  </div>
</div>

<style>
  .lanes {
    display: grid;
    gap: var(--s1);
    font-size: var(--t2);
  }
  .lane,
  .axis {
    display: grid;
    grid-template-columns: minmax(7rem, 12rem) minmax(0, 1fr);
    align-items: center;
    gap: var(--s3);
  }
  .lane {
    padding: var(--s2);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--muted) 6%, var(--surface));
  }
  .axis {
    padding: 0 var(--s2);
  }
  .sorts {
    justify-self: end;
  }
  .head {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .pile {
    display: flex;
    height: 0.45rem;
  }
  .pile i {
    --c: var(--muted);
    flex-basis: 0;
    min-width: 3px;
    border-bottom: 2px solid var(--c);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--c) 15%, var(--surface)), color-mix(in srgb, var(--c) 55%, var(--surface)));
  }
  .pile .pending {
    --c: var(--warn);
  }
  .pile .running {
    --c: var(--accent);
  }
  .pile .executed {
    --c: var(--ok);
  }
  .pile .failed {
    --c: var(--bad);
  }
  .decided {
    color: var(--muted);
    font-size: var(--t1);
  }
  .lot {
    font-size: var(--t1);
  }
  .lot.deny {
    color: var(--bad-ink);
  }
  .name {
    all: unset;
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
    cursor: pointer;
  }
  .name:focus-visible {
    outline: 2px solid var(--accent);
  }
  .name span,
  .chip span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .track {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    min-width: 0;
  }
  .track.placed {
    position: relative;
    height: 1.9rem;
  }
  .chip {
    display: flex;
    align-items: center;
    gap: var(--s1);
    box-sizing: border-box;
    max-width: 100%;
    height: 1.9rem;
    padding: 0 var(--s2);
    border: 1px solid var(--accent);
    border-radius: var(--r2);
    background: var(--accent-soft);
    color: inherit;
    text-decoration: none;
  }
  .placed .chip {
    position: absolute;
  }
  .chip.on {
    border-width: 2px;
    font-weight: 600;
  }
  .chip.blocked {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .ticks {
    position: relative;
    height: 1.2rem;
    color: var(--muted);
  }
  .ticks i {
    position: absolute;
    font-style: normal;
    white-space: nowrap;
  }
  /* Narrow: the name over its requests. */
  @media (max-width: 600px) {
    .lane,
    .axis {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s1);
    }
  }
</style>
