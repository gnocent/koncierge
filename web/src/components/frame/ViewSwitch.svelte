<script lang="ts">
  // The views of one subject, as toggle icons (2 to 4, the table last): a coloured pictogram each, the title in a bubble and for the readers of the screen.
  import CurveIcon from '../CurveIcon.svelte';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Picto } from '../../lib/pictos';

  export type ViewItem = { id: string; titre: string; picto: Picto; testid: string; off?: boolean; why?: string;
    /** The question the view answers, one line: the bubble says "title: question". */
    bulle?: string };

  /** `noms`: the name of each view is written beside its icon (the line of choice of v0.59). */
  let { items, valeur, onchange, noms = false }: { items: ViewItem[]; valeur: string; onchange: (id: string) => void; noms?: boolean } = $props();
</script>

<span class="views" class:noms role="group" aria-label={t('frame.views.label')}>
  {#each items as i (i.id)}
    {@const bubble = i.bulle ? `${i.titre} : ${i.bulle}` : i.titre}
    {#if i.off}
      <span class="host" use:tip={i.why ?? i.titre}>
        <button type="button" disabled aria-pressed={false} aria-label={i.titre} data-testid={i.testid}>
          <CurveIcon name={i.picto} size={16} testid="{i.testid}-icon" />{#if noms}<span>{i.titre}</span>{/if}
        </button>
      </span>
    {:else}
      <button type="button" aria-pressed={i.id === valeur} aria-label={i.titre} use:tip={bubble} data-testid={i.testid} onclick={() => onchange(i.id)}>
        <CurveIcon name={i.picto} size={16} testid="{i.testid}-icon" />{#if noms}<span>{i.titre}</span>{/if}
      </button>
    {/if}
  {/each}
</span>

<style>
  .views {
    display: inline-flex;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
  }
  button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 28px;
    background: var(--surface);
    color: var(--muted);
    cursor: pointer;
  }
  .noms button {
    gap: var(--s2);
    width: auto;
    height: 30px;
    padding: 0 var(--s3);
    font-family: inherit;
    font-size: var(--t2);
    white-space: nowrap;
  }
  .noms button[aria-pressed='true'] {
    color: var(--accent);
    font-weight: 600;
  }
  .host {
    display: inline-flex;
  }
  button:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  button:hover:not(:disabled) {
    background: var(--row-hover);
  }
  button[aria-pressed='true'] {
    background: var(--accent-soft);
    box-shadow: inset 0 -2px 0 var(--accent);
  }
  button:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: -2px;
  }
</style>
