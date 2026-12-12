<script lang="ts" module>
  const rails = new Set<() => void>();
  /** A change made outside the rail (a card of Activity): every rail on screen reads again. */
  export const reloadRails = () => rails.forEach((r) => r());
</script>

<script lang="ts">
  // The rail under the time band (v33, lot D4a, step 27): the annotations and declared changes of the cluster that fall in the window of the
  // band, one mark each, a thick stroke for a duration. Nothing is drawn, and no room is kept, when there is nothing to put on it. A click opens
  // the card of the annotation under the rail, one at a time. Read once a minute (a window that slides by seconds does not read again).
  import { listAnnotations, type Annotation } from '../lib/api/chronicle';
  import { MARK_COLOURS } from '../lib/marks';
  import { shortTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { reloadMarks } from '../lib/marksRead.svelte';
  import AnnotationCard from './AnnotationCard.svelte';

  let { cluster, from, to }: { cluster: string; /** The window of the band, ms. */ from: number; to: number } = $props();

  const MINUTE = 60_000;
  let notes = $state.raw<Annotation[]>([]);
  let open = $state<number | null>(null);
  let bump = $state(0);
  const lo = $derived(Math.floor(from / MINUTE) * MINUTE);
  const hi = $derived(Math.ceil(to / MINUTE) * MINUTE);

  $effect(() => {
    void bump;
    let alive = true;
    listAnnotations(cluster, lo, hi).then(
      (r) => alive && (notes = r.items),
      () => undefined,
    );
    return () => {
      alive = false;
    };
  });
  $effect(() => {
    const again = () => bump++;
    rails.add(again);
    return () => rails.delete(again);
  });
  $effect(() => {
    const id = setInterval(() => bump++, MINUTE);
    return () => clearInterval(id);
  });

  const pct = (ms: number) => Math.min(100, Math.max(0, ((ms - from) / (to - from)) * 100));
  const shown = $derived(notes.filter((a) => (a.to && a.to > a.from ? a.to : a.from) >= from && a.from <= to));
  const card = $derived(shown.find((a) => a.id === open));
  const colour = (a: Annotation) => (a.nature === 'change' ? MARK_COLOURS.declared : MARK_COLOURS.note);
  const kind = (a: Annotation) => t(a.nature === 'change' ? 'marks.kind.declared' : 'marks.kind.note');
</script>

{#if shown.length}
  <div class="rail" data-testid="time-rail" role="group" aria-label={t('rail.label')}>
    <div class="line">
      {#each shown as a (a.id)}
        {@const span = a.to > a.from}
        <button
          class="mark"
          class:span
          class:open={open === a.id}
          data-testid={`rail-mark-${a.id}`}
          data-nature={a.nature}
          style:left={`${pct(a.from)}%`}
          style:width={span ? `max(8px, ${pct(a.to) - pct(a.from)}%)` : undefined}
          style:--c={colour(a)}
          aria-pressed={open === a.id}
          aria-label={`${kind(a)}, ${shortTime(a.from)}`}
          title={`${kind(a)} · ${a.text.slice(0, 80)}`}
          onclick={() => (open = open === a.id ? null : a.id)}
        ></button>
      {/each}
    </div>
    {#if card}
      <div class="card-box" data-testid="rail-card">
        {#key card.id}
          <AnnotationCard {cluster} id={card.id} onchanged={() => { open = null; bump++; reloadMarks(); }} />
        {/key}
        <button class="close" onclick={() => (open = null)}>{t('rail.close')}</button>
      </div>
    {/if}
  </div>
{/if}

<style>
  .rail {
    margin-top: 0.1rem;
  }
  .line {
    position: relative;
    height: 14px;
    border-top: 1px dashed var(--border);
  }
  .mark {
    position: absolute;
    top: 3px;
    width: 10px;
    height: 10px;
    margin-left: -5px;
    padding: 0;
    border: 2px solid var(--surface);
    border-radius: 50%;
    background: var(--c);
    cursor: pointer;
  }
  .mark.span {
    height: 8px;
    margin-left: 0;
    border-radius: 4px;
    border-width: 1px;
  }
  .mark.open {
    outline: 2px solid var(--text);
  }
  .card-box {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    margin-top: 0.3rem;
    padding: 0.5rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--surface);
  }
  .card-box :global(> :first-child) {
    flex: 1;
    min-width: 0;
  }
</style>
