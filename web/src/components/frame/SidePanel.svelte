<script lang="ts">
  // The column on the right: always drawn, stuck between the header and the foot. Empty, it is the folded rail « Que faire ? » of 40 px;
  // with something to show it opens (260 px, or 320 on the screens the table says), and shows in the order of rule 20 the preview of an
  // action, the detail of the object that was clicked, « Que faire ? ». The most urgent section is open, the others are only a title.
  import type { Snippet } from 'svelte';
  import { assistant } from '../../lib/assistant.svelte';
  import { session } from '../../lib/session.svelte';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Etat } from '../../lib/frame.svelte';

  let {
    etat,
    apercu,
    droite,
    large = false,
    rail = false,
    detailSansTitre = false,
  }: {
    etat?: Etat;
    /** The preview of an action (lot G). */
    apercu?: Snippet;
    /** The detail of the object that was clicked. */
    droite?: Snippet;
    large?: boolean;
    /** Forced to the rail (the assistant is open). */
    rail?: boolean;
    /** The detail has a title of its own: no button « Détail » (it stays open, whatever else is in the column). */
    detailSansTitre?: boolean;
  } = $props();

  const advice = $derived(etat?.conseils ?? []);
  const sections = $derived([apercu ? 'apercu' : '', droite ? 'detail' : '', advice.length ? 'todo' : ''].filter(Boolean));
  // The assistant open takes the room: the column goes back to the rail until it closes.
  const folded = $derived(rail || !!(session.info?.assistant?.panel && assistant.open) || sections.length === 0);
  let chosen = $state<string | null>(null);
  const opened = $derived(chosen && sections.includes(chosen) ? chosen : sections[0]);
  // An object that is clicked shows its detail, whatever section was open before it (the advice, opened by hand, stays folded under it),
  // but never while a gesture is under way: the preview comes first (rule 20), its reminder is open and the detail is a title under it.
  let hadDetail = false;
  let hadPreview = false;
  $effect(() => {
    const has = !!droite;
    const gesture = !!apercu;
    if (gesture && !hadPreview) chosen = 'apercu';
    else if (has && !hadDetail && !gesture) chosen = 'detail';
    hadDetail = has;
    hadPreview = gesture;
  });
</script>

<aside class="droite" class:large class:folded data-testid="side-panel" aria-label={t('frame.panel.label')}>
  {#if folded}
    <span class="vert">{t('frame.todo')}</span>
  {:else}
    {#if apercu}
      <section data-testid="side-preview">
        <button type="button" class="titre" aria-expanded={opened === 'apercu'} onclick={() => (chosen = 'apercu')}>{t('frame.preview')}</button>
        {#if opened === 'apercu'}{@render apercu()}{/if}
      </section>
    {/if}
    {#if droite}
      <section data-testid="side-detail">
        {#if detailSansTitre}
          {@render droite()}
        {:else}
          <button type="button" class="titre" aria-expanded={opened === 'detail'} onclick={() => (chosen = 'detail')}>{t('frame.detail')}</button>
          {#if opened === 'detail'}{@render droite()}{/if}
        {/if}
      </section>
    {/if}
    {#if advice.length}
      <section data-testid="side-todo">
        <button type="button" class="titre" aria-expanded={opened === 'todo'} onclick={() => (chosen = 'todo')}>{t('frame.todo')}</button>
        {#if opened === 'todo'}
          <ul>
            {#each advice as c, i (i)}
              <li>
                <span data-testid={c.texteTestid} use:tip={c.bulle}>{c.texte}</span>
                {#if c.action}
                  <button type="button" class="act" data-go onclick={c.action.run} data-testid={c.testid}>{c.action.texte}</button>
                {:else if c.href}
                  <a href={c.href} data-testid={c.testid}>{c.lien ?? c.texte}</a>
                {/if}
                {#if c.suite}{@render c.suite()}{/if}
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    {/if}
  {/if}
</aside>

<style>
  .droite {
    position: sticky;
    top: var(--sticky-top);
    flex: none;
    box-sizing: border-box;
    width: 260px;
    height: calc(100vh - var(--sticky-top) - var(--foot-h, 0px));
    padding: var(--s4);
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: var(--s4);
    border-left: 1px solid var(--border);
    background: var(--frame);
    backdrop-filter: var(--frame-blur);
  }
  .droite.large {
    width: 320px;
  }
  .droite.folded {
    width: 40px;
    padding: var(--s2);
    align-items: center;
  }
  /* On a narrow width the column does not stand beside the page (it would leave it 95 px): it goes under it, in the flow. */
  @media (max-width: 800px) {
    .droite,
    .droite.large,
    .droite.folded {
      position: static;
      width: auto;
      height: auto;
      border-left: none;
      border-top: 1px solid var(--border);
    }
    .vert {
      writing-mode: horizontal-tb;
    }
  }
  .vert {
    writing-mode: vertical-rl;
    font-size: var(--t2);
    font-weight: 600;
    color: var(--accent);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .titre {
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    text-align: left;
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 600;
    color: var(--muted);
    cursor: pointer;
  }
  .titre[aria-expanded='true'] {
    color: var(--text);
  }
  ul {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t2);
  }
</style>
