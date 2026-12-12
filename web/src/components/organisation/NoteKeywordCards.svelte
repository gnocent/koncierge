<script lang="ts">
  // The notes by keyword, as cards (v34, FI-1): a card per keyword with the number of its notes on a gauge, then its notes. A note stands
  // under each of its keywords; the ones with none are under the last card.
  import type { NoteItem } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { KeywordGroup } from '../../lib/notesGroups';
  import NoteLine from './NoteLine.svelte';

  let { groups, now, link, about }: { groups: KeywordGroup[]; now: number; link: (id: number) => string; about: (n: NoteItem) => string } = $props();
  const max = $derived(Math.max(1, ...groups.map((g) => g.notes.length)));
</script>

<div class="cards" data-testid="notes-keywords">
  {#each groups as g (g.keyword)}
    <section class="card" data-testid="notes-keyword-card" data-keyword={g.keyword}>
      <div class="head">
        <span class="kw" class:none={g.keyword === ''} data-testid="notes-keyword-name">{g.keyword === '' ? t('notes.noKeyword') : g.keyword}</span>
        <span class="count" title={tn('notes.count', g.notes.length)} data-testid="notes-keyword-count" data-count={g.notes.length}>
          <span class="bar"><i style:width="{(g.notes.length / max) * 100}%"></i></span><b>{num(g.notes.length)}</b>
        </span>
      </div>
      {#each g.notes as n (n.id)}
        <NoteLine note={n} {now} href={link(n.id)} about={about(n)} />
      {/each}
    </section>
  {/each}
</div>

<style>
  .cards {
    columns: 4 210px;
    column-gap: var(--s3);
  }
  .card {
    break-inside: avoid;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-bottom: var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }
  .kw {
    min-width: 0;
    padding: 0 var(--s2);
    border-radius: var(--r2);
    background: var(--accent-soft);
    color: var(--accent);
    font-size: var(--t1);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .kw.none {
    background: var(--surface-2);
    color: var(--muted);
  }
  .count {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .bar {
    display: inline-block;
    width: 44px;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
</style>
