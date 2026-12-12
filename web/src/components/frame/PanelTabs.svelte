<script lang="ts">
  // The panes of a screen (line 2), as links: the one in view carries `aria-current`, a count may follow the title.
  import { t } from '../../lib/i18n';

  export type PanelTab = { id: string; titre: string; href: string; n?: number; testid: string };

  let { items, courant }: { items: PanelTab[]; courant: string } = $props();
</script>

<nav class="tabs" aria-label={t('frame.panes.label')}>
  {#each items as i (i.id)}
    <a href={i.href} aria-current={i.id === courant ? 'page' : undefined} data-testid={i.testid}>
      {i.titre}{#if i.n !== undefined}<span class="n">{i.n}</span>{/if}
    </a>
  {/each}
</nav>

<style>
  .tabs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
  }
  a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s3);
    border-radius: var(--r1);
    color: var(--muted);
    font-size: var(--t2);
    font-weight: 500;
    white-space: nowrap;
    text-decoration: none;
  }
  a:hover {
    color: var(--text);
    background: var(--row-hover);
  }
  a[aria-current='page'] {
    color: var(--accent);
    background: var(--accent-soft);
    font-weight: 600;
  }
  a:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: 1px;
  }
  .n {
    margin-left: auto;
    padding-left: var(--s1);
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
  }
</style>
