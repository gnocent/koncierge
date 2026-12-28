<script lang="ts">
  // The bottom row of the card: the rules that watch, three cells wide, each with the measure that keeps it calm, and the rules cut here, two wide.
  // What the box at the top already shows is not said again.
  import type { GroupModel } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import Proof from './Proof.svelte';
  import type { WatchFacts } from './watch';

  let { cluster, model, facts, picked, onpick }: { cluster: string; model: GroupModel; facts: WatchFacts; picked: string | null; onpick: (kind: string) => void } = $props();

  const rules = (extra: Record<string, string> = {}) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  // At the top: what rings, else the first past its threshold, else the lag that does not grow.
  const watching = $derived.by(() => {
    // A created rule has its own box.
    const over = (facts.ringing.length ? facts.over : facts.over.slice(1)).filter((o) => !o.rule.name);
    const growing = !facts.ringing.length && !facts.over.length ? 'growing_lag' : null;
    return [...over.map((o) => o.rule), ...facts.watching.filter((r) => r.kind !== growing), ...facts.covered, ...facts.unmeasured.filter((r) => !r.name), ...facts.idle];
  });
</script>

<div class="watch">
  <section class="kept">
    <header><h3>{t('gsettings.head.watching')}</h3></header>
    <div class="cells three">
      {#each watching as r (r.kind)}<Proof rule={r} {model} href={rules()} picked={picked === r.kind} {onpick} />{/each}
    </div>
  </section>
  <section class="cut">
    <header>
      <h3>{tn('gsettings.head.off', facts.off.length)}</h3>
    </header>
    <div class="cells two">
      {#each facts.off as r (r.kind)}<Proof rule={r} {model} href={rules()} picked={picked === r.kind} {onpick} />{/each}
    </div>
  </section>
</div>

<style>
  .watch {
    display: grid;
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
    gap: var(--s4);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
    font-weight: 600;
  }
  .cells {
    display: grid;
    flex: 1;
    align-content: stretch;
    grid-auto-rows: 1fr;
    overflow: hidden;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
  }
  .cut .cells {
    border-style: dashed;
    background: color-mix(in srgb, var(--muted) 4%, var(--surface));
  }
  .three {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .two {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  /* Hairlines between the cells. */
  .cells > :global(*) {
    box-shadow: 1px 1px 0 var(--border);
  }
  @media (max-width: 700px) {
    .watch,
    .three,
    .two {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
