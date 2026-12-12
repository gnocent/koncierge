<script lang="ts">
  // Brokers to pick, as on the map: a box each, by rack and host. A click
  // takes a broker or leaves it. Those that cannot be picked stay in view,
  // switched off, and the disk of each one shows in its box. The head of each
  // rack and of each host is a block of its own: it takes all the brokers that
  // can be picked below it, or leaves them, and says how many are taken —
  // pressed for all of them, mixed for a part.
  import type { ClusterMap, MapBroker } from '../lib/api';
  import { num, pct } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { clusters } from '../lib/clusters.svelte';
  import { DISK_BAD } from '../lib/limits';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';

  let {
    map,
    picked,
    ontoggle,
    onset,
    title,
    name,
    holding,
    off,
    all,
    none,
  }: {
    map: ClusterMap;
    picked: number[];
    ontoggle: (id: number) => void;
    /** Takes (on) or leaves (off) several brokers at once: those of a rack or of a host. */
    onset: (ids: number[], on: boolean) => void;
    title: string;
    /** Names the pieces for the tests: two pickers share a form. */
    name: 'from' | 'pick' | 'avoid' | 'away';
    /** The brokers that hold the object today. */
    holding?: Set<number>;
    /** Those that cannot be picked. */
    off: (b: MapBroker) => boolean;
    all?: () => void;
    none?: () => void;
  } = $props();

  const used = (b: MapBroker) => (b.disk_total > 0 ? 1 - b.disk_usable / b.disk_total : 0);
  const taken = $derived(new Set(picked));

  /** The brokers of a rack or of a host that can be picked, how many are, and the state of its block. */
  function share(brokers: MapBroker[]): { free: number[]; n: number; state: 'true' | 'false' | 'mixed' } {
    const free = brokers.filter((b) => !off(b)).map((b) => b.id);
    const n = free.filter((id) => taken.has(id)).length;
    return { free, n, state: n === 0 ? 'false' : n === free.length ? 'true' : 'mixed' };
  }

  function label(b: MapBroker): string {
    const lines = [t('broker.title', { id: b.id }), t('placement.pick.tile', { replicas: num(b.replicas), leaders: num(b.leaders) })];
    if (b.disk_total > 0) lines.push(t('tile.disk', { pct: pct(used(b) * 100) }));
    if (holding?.has(b.id)) lines.push(t('placement.pick.holding'));
    if (b.lost) lines.push(t(b.fenced ? 'map.fenced' : 'map.lost'));
    return lines.join('\n');
  }
</script>

<div class="picker" role="group" aria-label={title} data-testid={name === 'pick' ? 'broker-picker' : name === 'avoid' ? 'avoid-picker' : 'source-picker'}>
  <div class="top">
    <span class="title">{title}</span>
    {#if holding}<span class="key" aria-hidden="true"><i></i>{t('placement.pick.holding')}</span>{/if}
    <span class="spacer"></span>
    {#if all && none}
      <button type="button" class="bulk" onclick={all} data-testid={`${name}-all`}>{t('placement.to.all')}</button>
      <button type="button" class="bulk" onclick={none} data-testid={`${name}-none`}>{t('placement.to.none')}</button>
    {/if}
    <span class="count" data-testid={name === 'pick' ? 'broker-picked' : name === 'avoid' ? 'avoid-picked' : 'source-picked'}>{tn('placement.pick.count', picked.length)}</span>
  </div>
  <div class="racks" style:--n={Math.min(map.racks.length, 4)}>
    {#each map.racks as rack (rack.name)}
      <section class="rack" class:lost={rack.lost}>
        {#if rack.name}<h4>{@render block('rack', rack.name, rack.machines.flatMap((m) => m.brokers))}</h4>{/if}
        {#each rack.machines as m (m.name)}
          <section class="machine" class:lost={m.lost}>
            <h5>{@render block('machine', m.name, m.brokers)}</h5>
            <div class="boxes">
              {#each m.brokers as b (b.id)}
                <button
                  type="button"
                  class="box"
                  class:holds={holding?.has(b.id)}
                  aria-pressed={picked.includes(b.id)}
                  aria-label={label(b)}
                  disabled={off(b)}
                  data-testid={`${name}-broker-${b.id}`}
                  use:tip={label(b)}
                  onclick={() => ontoggle(b.id)}
                >
                  {b.id}
                  <span class="disk" aria-hidden="true"><i class:warn={used(b) >= clusters.diskTarget()} class:bad={used(b) >= DISK_BAD} style:--w={used(b)}></i></span>
                </button>
              {/each}
            </div>
          </section>
        {/each}
      </section>
    {/each}
  </div>
</div>

<!-- The head of a rack or of a host: one block for all the brokers below it. -->
{#snippet block(kind: 'rack' | 'machine', text: string, brokers: MapBroker[])}
  {@const s = share(brokers)}
  <button
    type="button"
    class="group"
    aria-pressed={s.state}
    disabled={!s.free.length}
    data-testid={`${name}-${kind}-${text}`}
    use:tip={t('placement.pick.group', { name: text })}
    onclick={() => onset(s.free, s.state !== 'true')}
  >
    <Icon name={kind} size={kind === 'rack' ? 13 : 12} />
    {text}
    <span class="share">{s.n}/{s.free.length}</span>
  </button>
{/snippet}

<style>
  .picker {
    flex: 1 1 100%;
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.1rem 0.8rem;
    margin-bottom: 0.25rem;
    font-size: 0.74rem;
    color: var(--muted);
  }
  .key {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .key i {
    display: inline-block;
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 2px;
    box-shadow: inset 0 0 0 1.5px var(--role-leader);
  }
  .count {
    font-variant-numeric: tabular-nums;
  }
  .bulk {
    padding: 0 0.45rem;
    font-size: 0.74rem;
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(var(--n), minmax(0, 1fr));
    gap: 0.4rem;
    align-items: start;
  }
  .rack {
    min-width: 0;
  }
  h4 {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    margin: 0 0 0.2rem;
    font-size: 0.8rem;
    font-weight: 600;
  }
  .rack.lost h4 {
    color: var(--bad-ink);
  }
  /* Full = all taken, a dashed outline = a part, with the count to read it without colour. */
  .group {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.05rem 0.4rem;
    border-radius: 4px;
    background: var(--tile);
    border-color: var(--tile-border);
  }
  .share {
    font-size: 0.7rem;
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .group[aria-pressed='mixed'] {
    border-style: dashed;
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .group[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .group[aria-pressed='true'] .share {
    color: inherit;
  }
  .machine {
    padding: 0.2rem 0.35rem 0.3rem;
    margin-bottom: 0.3rem;
    border-radius: var(--radius);
    background: var(--well);
  }
  .machine.lost {
    box-shadow: inset 0 0 0 1px var(--bad);
  }
  h5 {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    margin: 0 0 0.2rem;
    font-size: 0.74rem;
    font-weight: 500;
    color: var(--muted);
  }
  .boxes {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
  }
  /* Full = picked, an outline = holds it today: read without colour too. */
  .box {
    position: relative;
    width: 2.3rem;
    height: 1.9rem;
    padding: 0 0 3px;
    border-radius: 4px;
    font-size: 0.82rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    background: var(--tile);
    border-color: var(--tile-border);
  }
  .box.holds {
    box-shadow: inset 0 0 0 1.5px var(--role-leader);
  }
  .box[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .box.holds[aria-pressed='true'] {
    box-shadow: inset 0 0 0 1.5px var(--role-leader), var(--pick-shadow);
  }
  .disk {
    position: absolute;
    left: 3px;
    right: 3px;
    bottom: 2px;
    height: 2px;
    overflow: hidden;
    background: var(--border);
  }
  .disk i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--disk);
  }
  .disk i.warn {
    background: var(--warn);
  }
  .disk i.bad {
    background: var(--bad);
  }
  @media (max-width: 700px) {
    .racks {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
