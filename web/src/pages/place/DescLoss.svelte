<script lang="ts">
  // « S'il tombe » / « Si elle tombe » (Description of a rack or of a machine): what the loss would cost, drawn without a click. Four tiles
  // (leaders to elect again, partitions under the min ISR, partitions offline, consumer groups touched), then the topics touched as a
  // treemap: the area is the partitions touched, the tint the share of them under the min ISR. Reads nothing: the page gives the model.
  import BlockMap, { type Block } from '../../components/BlockMap.svelte';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { LossModel } from '../../lib/placeDesc';
  import type { PlaceRef } from '../../lib/placeFil';

  let {
    ref,
    model,
    state,
    lost,
    onretry,
    onsim,
    hrefOfTopic,
  }: { ref: PlaceRef; model: LossModel; state: 'loading' | 'ok' | 'failed'; lost: boolean; onretry: () => void; onsim: () => void; hrefOfTopic: (name: string) => string } = $props();

  const ids = { leaders: 'place-loss-leaders', minIsr: 'place-loss-min-isr', offline: 'place-loss-offline', groups: 'place-loss-groups' } as const;
  const key = (s: 'title' | 'sim' | 'lost') => `phys.place.loss.${s}.${ref.scope}` as const;
  // None under the min ISR, a share of them, all of them: three tints, never one that says nothing.
  const tint = (share: number) => (share <= 0 ? 'none' : share >= 1 ? 'bad' : 'warn');
  const blocks = $derived.by<Block[]>(() => {
    const out: Block[] = model.blocks.map((b) => {
      const parts = tn('phys.place.loss.partitions', b.touched);
      return { name: b.name, value: Math.max(b.touched, 1), href: hrefOfTopic(b.name), state: tint(b.minIsrShare), lead: parts, tip: `${b.name} · ${parts}` };
    });
    if (model.rest > 0) {
      const name = tn('phys.place.loss.others', model.rest);
      out.push({ name, value: Math.max(1, ...model.blocks.map((b) => b.touched)) / 2, href: '#', lead: '', tip: name });
    }
    return out;
  });
  // The block of the others is not a link: its anchor goes nowhere.
  const stay = (e: MouseEvent) => {
    if ((e.target as Element).closest('a')?.getAttribute('href') === '#') e.preventDefault();
  };
  const legend = [
    ['none', 'phys.place.loss.legend.none'],
    ['warn', 'phys.place.loss.legend.some'],
    ['bad', 'phys.place.loss.legend.all'],
  ] as const;
</script>

<section class="loss panel zone" data-testid="place-loss">
  <header>
    <h3>{t(key('title'))} <span>{t('phys.place.loss.sub')}</span></h3>
    <button type="button" class="sim" onclick={onsim} data-testid="place-loss-sim">{t(key('sim'))}</button>
  </header>
  {#if lost}
    <p class="muted" data-testid="place-loss-lost">{t(key('lost'))}</p>
  {:else if state === 'loading'}
    <p class="muted" data-testid="place-loss-loading">{t('common.loading')}</p>
  {:else if state === 'failed'}
    <p class="failed" data-testid="place-loss-error">{t('phys.place.loss.error')} <button type="button" onclick={onretry}>{t('phys.place.loss.retry')}</button></p>
  {:else}
    <div class="tiles">
      {#each model.tiles as tile (tile.key)}
        <div class="tile {tile.tone}" data-testid={ids[tile.key]}>
          <b>{tile.value === null ? '—' : num(tile.value)}</b>
          <span>{t(`phys.place.loss.tile.${tile.key}`)}</span>
        </div>
      {/each}
    </div>
    <h4>{t('phys.place.loss.topics.title')} <span>{t('phys.place.loss.topics.sub')}</span></h4>
    {#if !blocks.length}
      <p class="muted" data-testid="place-loss-topics-empty">{t('phys.place.loss.topics.empty')}</p>
    {:else}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div onclickcapture={stay} data-testid="place-loss-topics"><BlockMap {blocks} testid="place-loss-map" prefix="place-loss-topic-" /></div>
      <p class="legend">
        {#each legend as [s, k] (s)}<span><i class="dot {s}"></i>{t(k)}</span>{/each}
      </p>
    {/if}
  {/if}
</section>

<style>
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--s2);
    margin: 0 0 var(--s2);
  }
  h3,
  h4 {
    margin: 0;
    font-size: var(--t3);
  }
  h4 {
    margin: var(--s3) 0 var(--s2);
    font-size: var(--t1);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }
  h3 span,
  h4 span {
    font-size: var(--t1);
    font-weight: 400;
    text-transform: none;
    letter-spacing: 0;
    color: var(--muted);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(9.5rem, 1fr));
    gap: var(--s2);
  }
  .tile {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
  }
  .tile b {
    font-size: var(--t5);
    font-variant-numeric: tabular-nums;
  }
  .tile span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .tile.warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 10%, var(--tile));
  }
  .tile.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 9%, var(--tile));
  }
  .tile.warn b {
    color: var(--warn-ink);
  }
  .tile.bad b {
    color: var(--bad-ink);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .dot.warn {
    background: linear-gradient(135deg, var(--role-follower), var(--warn));
  }
  .dot.bad {
    background: linear-gradient(135deg, var(--warn), var(--bad));
  }
  .failed {
    color: var(--bad-ink);
  }
</style>
