<script lang="ts">
  // The points of attention of the fleet by horizon (right column of Control and Topology): now, soon, to watch. It words and links
  // what `groupByHorizon` ranked; a line opens where `NextActions` opens it, and « Que faire ? » opens the cluster on the same point.
  import type { FleetAction, FleetItem } from '../../lib/api';
    import { groupByHorizon, HORIZONS, nowCounts, type Horizon } from '../../lib/fleetHorizon';
  import { dateTime } from '../../lib/format';
    import { t, type Key } from '../../lib/i18n';
    import CurveIcon from '../CurveIcon.svelte';
    import Info from '../Info.svelte';
  import { tn, type PluralKey } from '../../lib/i18n';
  import FleetActionLine from './FleetActionLine.svelte';

  let { actions, items = [], total = actions.length, shown = 4 }: { actions: FleetAction[]; items?: FleetItem[]; /** The points the server counted: more than `actions` when it cut the list. */ total?: number; /** Lines kept per horizon before the fold. */ shown?: number } = $props();

  const groups = $derived(groupByHorizon(actions, items));
  const lastRead = $derived(Math.max(0, ...items.map((c) => c.last_contact ?? 0)));
  const sub = (h: Horizon): string => {
    const ls = groups[h];
    const n = (l: string) => ls.filter((x) => x.action.level === l).length;
    if (h === 'now') {
      const c = nowCounts(ls);
      return [c.severe ? tn('fleet.pill.severe', c.severe) : '', c.lost ? `${c.lost} ${tn('fleet.ind.unreachable', c.lost)}` : ''].filter(Boolean).join(', ');
    }
    if (h === 'soon') return t('fleet.horizon.soonSub');
    return [n('warn') ? tn('fleet.pill.warn', n('warn')) : '', n('info') ? tn('fleet.pill.info', n('info')) : ''].filter(Boolean).join(' · ');
  };
  let open = $state<Record<Horizon, boolean>>({ now: false, soon: false, watch: false });
</script>

<section class="panel horizon" aria-labelledby="fleet-horizon-h" data-testid="fleet-horizon">
  <!-- The bubble is beside the heading, not in it: its text would become part of the name of the heading. -->
  <div class="hd">
    <h2 id="fleet-horizon-h"><CurveIcon name="bell" size={24} testid="fleet-horizon-picto" />{t('fleet.horizon.title')} <span class="cnt">{total}</span></h2>
    <Info text={t('fleet.horizon.help')} />
  </div>
  {#if actions.length === 0}
    <p class="calm" data-testid="fleet-horizon-none">{lastRead ? t('fleet.horizon.calm', { at: dateTime(lastRead) }) : t('fleet.horizon.calmNever')}</p>
  {:else}
    {#if total > actions.length}<p class="cut muted" data-testid="fleet-horizon-cut">{t('fleet.actions.cut', { n: actions.length, total })}</p>{/if}
    {#each HORIZONS as h (h)}
      {@const lines = groups[h]}
      {#if lines.length}
        <section class="grp" data-horizon={h} aria-labelledby={`fleet-horizon-${h}-h`} data-testid={`fleet-horizon-${h}`}>
          <h3 id={`fleet-horizon-${h}-h`}><span class="t">{t(`fleet.horizon.${h}` as Key)}</span> <span class="n">{lines.length}</span> <span class="m">· {sub(h)}</span></h3>
          <ol>
            {#each open[h] ? lines : lines.slice(0, shown) as l (l.action.cluster + l.action.id)}
              <FleetActionLine action={l.action} error={l.error} />
            {/each}
          </ol>
          {#if lines.length > shown}
            <button type="button" class="more" aria-expanded={open[h]} onclick={() => (open[h] = !open[h])} data-testid={`fleet-horizon-more-${h}`}>
              {open[h] ? t('fleet.horizon.less') : t('fleet.horizon.more', { n: lines.length - shown })}
            </button>
          {/if}
        </section>
      {/if}
    {/each}
  {/if}
</section>

<style>
  .horizon {
    padding: 0;
    overflow: hidden;
    background: linear-gradient(180deg, var(--glass-hi), var(--glass));
    backdrop-filter: blur(16px) saturate(1.3);
  }
  .hd {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    padding: var(--s3) var(--s4);
    border-bottom: 1px solid var(--border);
  }
  h2 {
    margin: 0;
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t3);
    font-weight: 600;
    white-space: nowrap;
  }
  .hd :global(.info) {
    margin-left: auto;
  }
  .cnt {
    font-size: var(--t1);
    font-weight: 600;
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
  }
  .grp {
    --hue: var(--muted);
    position: relative;
    padding: 0 0 var(--s2);
  }
  .grp[data-horizon='now'] {
    --hue: var(--bad);
  }
  .grp[data-horizon='soon'] {
    --hue: var(--warn);
  }
  .grp[data-horizon='watch'] {
    --hue: color-mix(in srgb, var(--accent) 50%, #c23fe0);
  }
  /* The coloured strip of the section runs all along its lines. */
  .grp::before {
    content: '';
    position: absolute;
    left: 0;
    top: var(--s2);
    bottom: var(--s2);
    width: 3px;
    border-radius: var(--r1);
    background: var(--hue);
  }
  h3 {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    margin: 0;
    padding: var(--s2) var(--s4) var(--s1);
    font-size: var(--t2);
    font-weight: 600;
  }
  h3 .t {
    white-space: nowrap;
  }
  h3 .n {
    color: var(--muted);
    font-weight: 600;
  }
  h3 .m {
    color: var(--muted);
    font-weight: 400;
    font-size: var(--t1);
  }
  .cut {
    margin: 0;
    padding: var(--s2) var(--s4) 0;
    font-size: var(--t1);
  }
  .calm {
    margin: 0;
    padding: var(--s4);
    color: var(--ok-ink);
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  ol :global(li) {
    padding: var(--s2) var(--s3) var(--s2) var(--s4);
    gap: var(--s2);
    border-top: 1px solid var(--border);
  }
  ol :global(li:hover) {
    background: color-mix(in srgb, var(--accent) 5%, transparent);
  }
  ol :global(li > .picto svg) {
    width: 32px;
    height: 32px;
  }
  ol :global(.ph) {
    font-weight: 500;
  }
  ol :global(.chip) {
    background: color-mix(in srgb, var(--accent) 11%, transparent);
    box-shadow: none;
  }
  ol :global(.todo) {
    padding: 0 var(--s3);
    border-radius: var(--r1);
    background: var(--accent-soft);
    font-weight: 500;
    white-space: nowrap;
  }
  ol :global(.todo:hover) {
    text-decoration: none;
    filter: brightness(1.08);
  }
  .more {
    margin: var(--s1) var(--s4) 0;
  }
</style>
