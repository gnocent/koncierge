<script lang="ts">
  // Under an answer of the assistant that lit the screen: the zones shown so far, one line each, the one in view framed; a click
  // goes back to it. Closed or left, it gives every line: they are the answer. One button goes on (Next), then shows again (Replay);
  // Show opens the screen and lights it again.
  import { untrack } from 'svelte';
  import { ligneDe, memeEcran } from '../../lib/aide/guide';
  import { lecteur } from '../../lib/aide/lecteur.svelte';
  import { assistant, type ChatGuide } from '../../lib/assistant.svelte';
  import { marks, t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';

  let { guide }: { guide: ChatGuide } = $props();

  const etapes = $derived(assistant.guideEtapes(guide));
  /** This guide is the one the reader shows (an older answer keeps its own, and is not it), on the screen it is for. */
  const actif = $derived(
    lecteur.ouvert && lecteur.source === 'assistant' && lecteur.etapes === etapes && (!guide.link || memeEcran(guide.link, router.path + router.search)),
  );
  /** The last step shown so far: a line is kept for each of those before it, even one whose zone was not on the screen. */
  let atteint = $state(-1);
  $effect(() => {
    const i = actif ? lecteur.i : -1;
    untrack(() => (atteint = Math.max(atteint, i)));
  });

  function aller(j: number) {
    if (actif) lecteur.aller(j);
    else assistant.showGuide(guide, j);
  }
  const fin = $derived(actif && lecteur.i >= etapes.length - 1);
  /** The last zone was shown once: the button then says Replay. */
  const fini = $derived(atteint >= etapes.length - 1);
  const lignes = $derived(actif || assistant.guideOuvre ? etapes.slice(0, atteint + 1) : etapes);
</script>

{#if etapes.length}
  <div class="guide" data-testid="assistant-guide">
    {#if lignes.length}
      <ol>
        {#each lignes as e, j (j)}
          <li>
            <button type="button" class:ici={actif && lecteur.i === j} aria-current={actif && lecteur.i === j ? 'step' : undefined} onclick={() => aller(j)} data-testid="assistant-guide-etape">
              <span class="n">{e.rang ?? j + 1}</span>
              <span class="l">{marks(ligneDe(e))}</span>
            </button>
          </li>
        {/each}
      </ol>
    {/if}
    {#if actif && !fin}
      <button type="button" class="act" onclick={() => lecteur.suivant()} data-testid="assistant-guide-suivant">{t('aide.suivant')}</button>
    {:else if fin}
      <button type="button" class="act" onclick={() => lecteur.fermer()} data-testid="assistant-guide-terminer">{t('aide.terminer')}</button>
    {:else}
      <button type="button" class="act" onclick={() => assistant.showGuide(guide)} data-testid="assistant-guide-montrer">{t(fini ? 'aide.guide.revoir' : 'aide.guide.montrer')}</button>
    {/if}
  </div>
{/if}

<style>
  .guide {
    margin-top: var(--s2);
    display: grid;
    gap: var(--s2);
    justify-items: start;
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
    width: 100%;
  }
  li button {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    width: 100%;
    padding: var(--s1) var(--s2);
    text-align: left;
    border: 1px solid transparent;
    border-radius: var(--r1);
    background: transparent;
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
  li button:hover {
    background: color-mix(in srgb, var(--accent) 8%, transparent);
  }
  li button.ici {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }
  .n {
    flex: none;
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    background: var(--accent);
    color: #fff;
    font-size: var(--t1);
    font-weight: 600;
  }
  .l {
    line-height: 1.4;
  }
  .act {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
</style>
