<script lang="ts">
  // One annotation on a line of its own, the full width of the events (v33, lot D4a, step 37): when, about what, the text, who and the reference.
  // It is what a person wrote, not an event of the cluster: the line says so by its pictogram and its nature, and never links it to what stands near.
  import type { Annotation } from '../lib/api/chronicle';
  import { dateTime } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { href } from '../lib/router.svelte';
  import { MARK_PICTOS } from '../lib/marks';
  import { objectPath } from '../lib/marksLinks';
  import CurveIcon from './CurveIcon.svelte';
  import AnnotationCard from './AnnotationCard.svelte';

  // With `onchanged` it is changed and removed here.
  let { cluster, note, onchanged }: { cluster: string; note: Annotation; onchanged?: () => void } = $props();

  const what = $derived(note.scope === 'cluster' ? t('evnote.scope.cluster') : note.name);
  const target = $derived(note.scope === 'topic' || note.scope === 'group' || note.scope === 'broker' ? objectPath(cluster, note.scope, note.name) : '');
</script>

<li class="note" data-testid="events-note" data-nature={note.nature}>
  <CurveIcon name={MARK_PICTOS[note.nature === 'change' ? 'declared' : 'note']} size={16} />
  <span class="when">{dateTime(note.from, true)}</span>
  {#if note.to}<span class="muted small">{t('evnote.span', { to: dateTime(note.to, true) })}</span>{/if}
  <b>{t(`note.nature.${note.nature === 'change' ? 'change' : 'note'}` as Key)}</b>
  <span class="muted">{t('evnote.on', { what: '' }).trim()}</span>
  {#if target}<a class="mono" href={href(target)}>{what}</a>{:else}<span class="mono">{what}</span>{/if}
  <span class="text" data-testid="events-note-text">{note.text}</span>
  <span class="muted small">{note.author}</span>
  {#if note.ref}<span class="mono small" data-testid="events-note-ref">{note.ref}</span>{/if}
  {#if onchanged}<span class="acts"><AnnotationCard {cluster} id={note.id} bare {onchanged} /></span>{/if}
</li>

<style>
  .note {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    padding: var(--s1) var(--s2);
    border-left: 3px solid var(--accent);
    background: var(--layer);
    border-radius: var(--r1);
    font-size: var(--t1);
    list-style: none;
  }
  .acts {
    flex-basis: 100%;
  }
  .when {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .text {
    flex: 1 1 24rem;
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
