<script lang="ts">
  // VP-13 (v34 P1 a19): the ribbons of replication between the racks, laid over the map. Presentation only: the parent gives the columns
  // (`rackFlowColumns`). A ribbon is as wide as what is copied, amber when some copies are out of sync, red when most are; the state is
  // always told by a word too, never by the colour alone. The rate is deduced from the placement: the bubble says so.
  import { t } from '../../lib/i18n';
  import type { RackFlowColumns, RackFlowLink } from '../../lib/physique/flow';
  import { tip } from '../../lib/tip';

  let { cols }: { cols: RackFlowColumns } = $props();

  const W = 1000;
  const H = 70;
  const racks = $derived(cols.middle.filter((n) => n.kind === 'rack'));
  const x = (i: number) => ((i + 0.5) * W) / Math.max(1, racks.length);
  const links = $derived(cols.links.filter((l) => l.kind === 'replica' && l.source !== l.target));
  const name = (id: string) => {
    const n = racks.find((r) => r.id === id);
    return !n || n.name === '' ? t('phys.rf.noRack') : n.name;
  };
  const level = (l: RackFlowLink): 'ok' | 'warn' | 'bad' => (l.outOfSync <= 0 ? 'ok' : l.outOfSync * 2 >= l.partitions ? 'bad' : 'warn');
  const word = (l: RackFlowLink) => (l.outOfSync > 0 ? t('phys.rr.late', { n: l.outOfSync }) : t('phys.rr.sync'));
  const d = (l: RackFlowLink) => {
    const a = racks.findIndex((r) => r.id === l.source);
    const b = racks.findIndex((r) => r.id === l.target);
    if (a < 0 || b < 0) return null;
    const lift = Math.min(H - 6, 14 + Math.abs(a - b) * 16);
    return `M ${x(a)} ${H} C ${x(a)} ${H - lift}, ${x(b)} ${H - lift}, ${x(b)} ${H}`;
  };
</script>

{#if racks.length > 1 && links.length}
  <div class="rubans" role="group" aria-label={t('phys.rr.label')} data-testid="rack-ribbons">
    <svg viewBox="0 0 {W} {H}" preserveAspectRatio="none" aria-hidden="true">
      {#each links as l (l.source + '>' + l.target)}
        {@const path = d(l)}
        {#if path}
          <path d={path} class="ruban {level(l)}" class:unmeasured={l.unmeasured} stroke-width={Math.max(2, Math.round(2 + l.weight * 12))} vector-effect="non-scaling-stroke" data-testid="rack-ribbon" data-link={l.source + '>' + l.target} data-level={level(l)} />
        {/if}
      {/each}
    </svg>
    <ul class="mots">
      {#each links as l (l.source + '>' + l.target)}
        <li class={level(l)} use:tip={t('phys.rr.tip', { source: name(l.source), target: name(l.target), partitions: l.partitions, state: word(l) })} data-testid="rack-ribbon-word">
          {name(l.source)} → {name(l.target)} · {word(l)}
        </li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .rubans {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  svg {
    width: 100%;
    height: 70px;
  }
  .ruban {
    fill: none;
    stroke-linecap: round;
    opacity: 0.8;
  }
  .ruban.ok {
    stroke: var(--ok);
  }
  .ruban.warn {
    stroke: var(--warn);
  }
  .ruban.bad {
    stroke: var(--bad);
  }
  .ruban.unmeasured {
    stroke-dasharray: 4 4;
  }
  .mots {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    color: var(--muted);
  }
  .mots .warn {
    color: var(--warn);
  }
  .mots .bad {
    color: var(--bad);
  }
</style>
