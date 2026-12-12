<script lang="ts">
  // v34 C3a.18 (GP-8): the partitions of one topic the group reads, one tile each. The colour is the lag of the PARTITION in time, on the scale of
  // the map of the topics (`level` gives its class, null when no rate is measured: grey), a partition nobody reads is hatched, the label is its
  // number; a sign marks a position past the end of its log or a partition assigned by hand (C3a.20, the reason is in the bubble, no colour
  // more). The bubble says partition, lag and holder. Presentation only: it draws the rows the page already has.
  import Icon from '../Icon.svelte';
  import type { Position } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  // Above this many partitions the tiles shrink one notch (two sizes, nothing cut).
  const MANY = 200;

  let {
    topic,
    rows,
    level,
    manual,
    total,
    href,
    holderOf,
    picked,
    onpick,
  }: {
    topic: string;
    rows: Position[];
    level: (p: Position) => string | null;
    manual: boolean;
    total: number;
    href: string;
    holderOf: (p: Position) => string | undefined;
    picked: number | null;
    onpick: (partition: number) => void;
  } = $props();

  const colour = (p: Position) => {
    const cls = level(p);
    return cls ? `var(--hm-${cls})` : 'var(--muted)';
  };
  // The sign of a tile and its reason: past the end of the log, assigned by hand.
  const sign = (p: Position) => (p.beyond_end ? '»' : manual ? '✎' : '');
  const reasons = (p: Position) => [p.beyond_end ? t('group.pg.beyond', { n: num(p.beyond_end) }) : '', manual ? t('group.pg.manual') : ''].filter(Boolean);
  const bubble = (p: Position) =>
    [
      t('group.pg.bubble', {
        p: p.partition,
        lag: p.lag === undefined ? t('group.pg.lagUnknown') : tn('flow.lag', p.lag),
        holder: holderOf(p) ?? t('group.pg.noReader'),
      }),
      ...reasons(p),
    ].join(' · ');
</script>

<section class="grid" aria-label={topic} data-testid="group-pgrid" data-topic={topic}>
  <header>
    <h3><a href={href} data-testid="group-pgrid-title">{topic}</a></h3>
    <span class="muted small" data-testid="group-pgrid-count">{tn('unit.partitions', rows.length)}</span>
    <span class="muted small" data-testid="group-pgrid-lag">{tn('flow.lag', total)}</span>
    <span class="spacer"></span>
    <a data-go class="act" href={href} data-testid="group-pgrid-crossing"><Icon name="flows" size={13} /> {t('group.go.crossing')}</a>
  </header>
  {#if rows.length === 0}
    <p class="muted small" data-testid="group-pgrid-nopos">{t('group.noPosition')}</p>
  {/if}
  <div class="tiles" class:small={rows.length > MANY}>
    {#each rows as p (p.partition)}
      {@const holder = holderOf(p)}
      <button
        type="button"
        class="tile"
        class:hatch={!holder}
        class:grey={level(p) === null}
        style:--c={colour(p)}
        data-sign={sign(p) ? (p.beyond_end ? 'beyond' : 'manual') : undefined}
        title={bubble(p)}
        aria-label={bubble(p)}
        aria-pressed={picked === p.partition}
        data-testid="group-part-{topic}-{p.partition}"
        onclick={() => onpick(p.partition)}>{num(p.partition)}{#if sign(p)}<i class="sign" aria-hidden="true">{sign(p)}</i>{/if}</button>
    {/each}
  </div>
</section>

<style>
  .grid {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .spacer {
    flex: 1;
  }
  .small {
    font-size: var(--t1);
  }
  .tiles {
    --size: 2.2rem;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--size), 1fr));
    gap: var(--s1);
  }
  .tiles.small {
    --size: 1.75rem;
  }
  .tile {
    --c: var(--hm-a0);
    position: relative;
    min-width: 0;
    height: var(--size);
    padding: 0;
    border: 1px solid var(--c);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--c) 55%, var(--surface-2));
    box-shadow: none;
    color: var(--text);
    font-size: var(--t1);
    line-height: 1;
    cursor: pointer;
  }
  .tile.grey {
    border-style: dotted;
    background: var(--surface-2);
  }
  .sign {
    position: absolute;
    top: 1px;
    right: 2px;
    font-size: var(--t1);
    font-style: normal;
    line-height: 1;
  }
  /* A partition nobody reads: hatched, as what is not known elsewhere. */
  .tile.hatch {
    background: repeating-linear-gradient(135deg, var(--grey) 0 2px, var(--surface-2) 2px 5px);
    border-style: dashed;
    border-color: var(--grey);
  }
  .tile[aria-pressed='true'] {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
</style>
