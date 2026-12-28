<script lang="ts">
  // The button of the title that explains the screen: a "?" and the word. It opens the explanation (lib/aide/lecteur) on the steps it is given.
  // Where the line of the title is short of room the word goes (Screen.svelte, data-n 3 to 6) and the 28 px "?" stays.
  import { lecteur } from '../../lib/aide/lecteur.svelte';
  import type { Etape } from '../../lib/aide/registre';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { texte, etapes }: { texte?: string; etapes: Etape[] } = $props();
</script>

<button
  type="button"
  class="expliquer"
  data-testid="aide-bouton"
  aria-label={t('aide.bouton.bulle')}
  use:tip={texte ?? t('aide.bouton.bulle')}
  onclick={(e) => lecteur.ouvrir(etapes, { source: 'bouton', depuis: e.currentTarget })}
>
  <span class="point" aria-hidden="true">?</span>
  <span class="mot" aria-hidden="true">{t('aide.bouton')}</span>
</button>

<style>
  .expliquer {
    display: inline-flex;
    align-items: center;
    flex: none;
    gap: var(--s1);
    height: 28px;
    min-width: 28px;
    box-sizing: border-box;
    margin-left: var(--s2);
    padding: 0 var(--s2) 0 0;
    border: 1px solid var(--accent);
    border-radius: 999px;
    background: transparent;
    color: var(--accent);
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 600;
    line-height: 1;
    white-space: nowrap;
    cursor: pointer;
  }
  .point {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    border-radius: 50%;
    font-weight: 700;
  }
  .expliquer:hover,
  .expliquer:focus-visible {
    background: var(--accent);
    color: var(--bg);
  }
  .expliquer:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  @media (prefers-reduced-motion: no-preference) {
    .expliquer {
      transition: background-color 0.12s;
    }
  }
</style>
