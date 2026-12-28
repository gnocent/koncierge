<script lang="ts">
  // What the curves of a page could not get of the chronicle (v33, lot D4a). Which marks they carry is chosen at the foot of the page
  // (`marks` in the address, components/frame/CompareFoot.svelte); here, once for every curve, why some are missing.
  import type { MarksScope } from '../lib/marks';
  import type { MarksContext } from '../lib/marksRead.svelte';
  import { t } from '../lib/i18n';
  import { dateTime } from '../lib/format';
  import CurveIcon from './CurveIcon.svelte';

  let { scope, read }: { scope: MarksScope; /** What the page read. */ read?: MarksContext } = $props();

  // The states that make a curve without marks: said once, with the reason, never as an error that the curve would share.
  const state = $derived.by<{ id: string; picto: 'events' | 'caution' | 'stamp' | 'lock'; title: string; body: string } | null>(() => {
    if (!read || scope === 'none') return null;
    if (read.failed) return { id: 'error', picto: 'caution', title: t('marks.error.title'), body: read.live === false ? t('marks.error.bodyPast') : t('marks.error.body') };
    if (!read.loaded) return null;
    if (read.partial) return { id: 'partial', picto: 'stamp', title: t('marks.partial.title'), body: t('marks.partialWhy', { n: 200 }) };
    if (!read.marks.length) return { id: 'empty', picto: 'events', title: t('marks.empty.title'), body: t('marks.empty.body') };
    return null;
  });
  const noGestures = $derived(!!read && scope !== 'none' && read.loaded && !read.gestures);
  // A window that ends now is always pending: it is said discreetly, next to the other states, never in their place.
  const waiting = $derived(!!read && scope !== 'none' && read.loaded && read.pending);
  const aside = $derived(!!read && scope === 'near' && read.loaded ? [read.nearToday ? { id: 'near-today', text: t('act.nearToday', { at: dateTime(read.nearAt) }) } : null, read.nearMore ? { id: 'near-more', text: t('act.nearMore', { n: read.nearMore }) } : null].filter((x) => x !== null) : []);
  const shown = $derived([state, noGestures ? { id: 'no-gestures', picto: 'lock' as const, title: t('marks.noGestures.title'), body: t('marks.noGestures.body') } : null].filter((s) => s !== null));
</script>

{#if waiting || aside.length || shown.length}
  <div class="pick" data-testid="marks-pick">
    {#if waiting}<p class="muted hint" data-testid="marks-pending">{t('marks.pending.note')}</p>{/if}
    {#each aside as a (a.id)}<p class="muted hint" data-testid={`marks-${a.id}`}>{a.text}</p>{/each}
    {#each shown as s (s.id)}
      <div class="co" role="status" data-testid={`marks-state-${s.id}`}>
        <CurveIcon name={s.picto} size={20} />
        <div><b>{s.title}</b>{#if s.body}<p>{s.body}</p>{/if}</div>
      </div>
    {/each}
  </div>
{/if}

<style>
  .pick {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    margin: var(--s1) 0 var(--s2);
  }
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well, var(--layer));
  }
  .co p {
    margin: var(--s1) 0 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .hint {
    margin: 0;
    font-size: var(--t1);
  }
</style>
