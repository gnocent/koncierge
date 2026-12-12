<script lang="ts">
  // One note in a list of cards (v34, FI-1): its title on two lines at most, how fresh it is on a small gauge, what it is about (unless the
  // group already says it), who and when. The title is text: the HTML of a title is never built. A click opens the note (`note=`).
  import type { NoteItem } from '../../lib/api';
  import { dateTime, utc } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { freshnessDays } from '../../lib/notesGroups';
  import NoteFreshness from './NoteFreshness.svelte';

  let { note, now, href, about }: { note: NoteItem; now: number; href: string; about?: string } = $props();
  const days = $derived(freshnessDays(note, now));
</script>

<div class="line" data-testid="note-card-line" data-id={note.id}>
  <NoteFreshness {days} />
  <a class="ti" {href} title={note.title} data-testid="note-card-link">{note.title}</a>
  <span class="de muted">
    {#if about}<span class="su" data-testid="note-card-about">{about}</span>{/if}
    <span title={`${utc(note.updated)} · ${tn('notes.fresh', days)}`}>{note.author} · {dateTime(note.updated)}</span>
  </span>
</div>

<style>
  .line {
    display: grid;
    grid-template-columns: 16px minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    padding: var(--s1);
    border-radius: var(--r1);
    align-items: start;
  }
  .line:hover {
    background: var(--row-hover);
  }
  .ti {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    overflow-wrap: anywhere;
    font-weight: 500;
    line-height: 1.3;
  }
  .de {
    grid-column: 2;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .su {
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    white-space: nowrap;
  }
</style>
