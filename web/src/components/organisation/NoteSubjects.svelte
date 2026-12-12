<script lang="ts">
  // The notes by subject, in three columns (v34, FI-1): the general ones, those of each team, those of each cluster. What a note is about
  // is the column and its heading, so the lines do not repeat it.
  import type { NoteItem } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { SubjectGroups } from '../../lib/notesGroups';
  import CurveIcon from '../CurveIcon.svelte';
  import NoteLine from './NoteLine.svelte';

  let { groups, now, link }: { groups: SubjectGroups; now: number; link: (id: number) => string } = $props();
  const count = (ns: { notes: NoteItem[] }[]) => ns.reduce((s, g) => s + g.notes.length, 0);
</script>

{#snippet lines(notes: NoteItem[])}
  {#each notes as n (n.id)}
    <NoteLine note={n} {now} href={link(n.id)} />
  {/each}
{/snippet}

<div class="cols" data-testid="notes-subjects">
  <section data-testid="notes-subject-general">
    <h3><CurveIcon name="note" size={14} /> {t('notes.sub.general')} <span class="muted n">{num(groups.general.length)}</span></h3>
    {#if groups.general.length === 0}<p class="muted">{t('notes.sub.none')}</p>{/if}
    {@render lines(groups.general)}
  </section>
  <section data-testid="notes-subject-teams">
    <h3><CurveIcon name="people" size={14} /> {t('notes.sub.teams')} <span class="muted n">{num(count(groups.teams))}</span></h3>
    {#if groups.teams.length === 0}<p class="muted">{t('notes.sub.none')}</p>{/if}
    {#each groups.teams as g (g.team)}
      <div data-testid="notes-subject-team" data-team={g.team}>
        <h4>{g.team}</h4>
        {@render lines(g.notes)}
      </div>
    {/each}
  </section>
  <section data-testid="notes-subject-clusters">
    <h3><CurveIcon name="cluster" size={14} /> {t('notes.sub.clusters')} <span class="muted n">{num(count(groups.clusters))}</span></h3>
    {#if groups.clusters.length === 0}<p class="muted">{t('notes.sub.none')}</p>{/if}
    {#each groups.clusters as g (g.cluster)}
      <div data-testid="notes-subject-cluster" data-cluster={g.cluster}>
        <h4>{g.cluster}</h4>
        {@render lines(g.notes)}
      </div>
    {/each}
  </section>
</div>

<style>
  .cols {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--s4);
  }
  section {
    min-width: 0;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  h4 {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  p {
    margin: 0;
    font-size: var(--t1);
  }
  .n {
    font-weight: 400;
  }
</style>
