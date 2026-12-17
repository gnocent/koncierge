<script lang="ts">
  // « Ses machines » (Description of a rack): one line per machine, its name, three small bars (CPU, memory, disk) with their share, the mark
  // of a lost one, a ↗ to the machine. A share that is not known is a dash, with no bar. Reads nothing: the page gives the model.
  import { LOAD_THRESHOLDS } from '../../lib/brokerHealth.svelte';
  import { pct } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import type { MachineRows } from '../../lib/placeDesc';
  import { tip } from '../../lib/tip';

  let { model, hrefOfMachine }: { model: MachineRows; hrefOfMachine: (name: string) => string } = $props();

  const NAME_MAX = 18;
  const cols = ['cpu', 'ram', 'disk'] as const;
  // The thresholds of the rest of the page: those of the load for the CPU and the memory, that of the disks (and its approach) for the disk.
  const DISK = { warn: 0.75, bad: 0.85 };
  const level = (v: number, c: (typeof cols)[number]) => { const l = c === 'disk' ? DISK : LOAD_THRESHOLDS; return v >= l.bad ? 'bad' : v >= l.warn ? 'warn' : ''; };
</script>

<section class="machines panel zone" data-testid="place-machines">
  <h3>{t('phys.place.machines.title')} <span>{t('phys.place.machines.sub')}</span></h3>
  <div class="head" aria-hidden="true">
    <span></span>
    {#each cols as c (c)}<span>{t(`phys.place.machines.${c}`)}</span>{/each}
    <span></span>
  </div>
  {#each model.rows as row (row.name)}
    <div class="row" class:lost={row.lost} data-testid="place-machine-row">
      <span class="name" title={row.name} use:tip={row.name}>{middle(row.name, NAME_MAX)}{#if row.lost} <em>{t('phys.place.machines.lost')}</em>{/if}</span>
      {#each cols as c (c)}
        {@const v = row[c]}
        <span class="cell">
          {#if v === null}
            <span class="val">—</span>
          {:else}
            <span class="gauge" aria-hidden="true"><i class={level(v, c)} style:--w={Math.min(1, Math.max(0, v))}></i></span>
            <span class="val">{pct(v * 100)}</span>
          {/if}
        </span>
      {/each}
      <a class="go" href={hrefOfMachine(row.name)} aria-label={t('phys.place.machines.open', { name: row.name })}>↗</a>
    </div>
  {/each}
  {#if model.rest > 0}<p class="muted rest" data-testid="place-machines-rest">{tn('phys.place.machines.rest', model.rest)}</p>{/if}
</section>

<style>
  h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  h3 span {
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  .head,
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1.4fr) repeat(3, minmax(0, 1fr)) 1rem;
    align-items: center;
    gap: var(--s1);
  }
  .head {
    font-size: var(--t1);
    color: var(--muted);
    text-align: center;
  }
  .row {
    padding: var(--s1) var(--s2);
    margin-top: var(--s1);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
  }
  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  .name em {
    font-style: normal;
    font-weight: 400;
    color: var(--bad-ink);
  }
  .row.lost {
    border-color: var(--bad);
  }
  .cell {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .val {
    min-width: 2.8em;
    font-variant-numeric: tabular-nums;
    text-align: right;
    color: var(--muted);
  }
  .gauge {
    position: relative;
    flex: 1;
    min-width: 0;
    height: 6px;
    overflow: hidden;
    border-radius: 999px;
    background: var(--border);
  }
  .gauge i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    border-bottom: 2px solid var(--disk);
    background: linear-gradient(90deg, color-mix(in srgb, var(--disk) 25%, transparent), var(--disk));
  }
  .gauge i.warn {
    border-bottom-color: var(--warn);
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 25%, transparent), var(--warn));
  }
  .gauge i.bad {
    border-bottom-color: var(--bad);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 25%, transparent), var(--bad));
  }
  .go {
    text-decoration: none;
  }
  .rest {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
</style>
