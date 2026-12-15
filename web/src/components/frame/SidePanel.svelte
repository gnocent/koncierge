<script lang="ts">
  // The column on the right: always drawn, stuck between the header and the foot. Empty, it is the folded rail « Que faire ? » of 40 px;
  // with something to show it opens (260 px, or 320 on the screens the table says), and shows in the order of rule 20 the preview of an
  // action, the detail of the object that was clicked, « Que faire ? ». The most urgent section is open, the others are only a title.
  import { tick, untrack, type Snippet } from 'svelte';
  import AssistantPanel from '../AssistantPanel.svelte';
  import { assistant } from '../../lib/assistant.svelte';
  import { session } from '../../lib/session.svelte';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Etat } from '../../lib/frame.svelte';

  let {
    etat,
    apercu,
    droite,
    large = false,
    detailSansTitre = false,
  }: {
    etat?: Etat;
    /** The preview of an action (lot G). */
    apercu?: Snippet;
    /** The detail of the object that was clicked. */
    droite?: Snippet;
    large?: boolean;
    /** The detail has a title of its own: no button « Détail » (it stays open, whatever else is in the column), but under the open
     *  assistant, where it folds to the button like the others: left open, it took the whole column and left the assistant no height. */
    detailSansTitre?: boolean;
  } = $props();

  const advice = $derived(etat?.conseils ?? []);
  const base = $derived([apercu ? 'apercu' : '', droite ? 'detail' : '', advice.length ? 'todo' : ''].filter(Boolean));
  // The assistant is the last block of the column, once it is configured. A column with nothing else to say stays the rail while the
  // assistant is closed (the button of the header opens it there).
  const hasAssistant = $derived(!!session.info?.assistant?.panel);
  // While the assistant is open it is the open block, whatever screen comes under it (an answer that navigates keeps it open).
  const assisting = $derived(hasAssistant && assistant.open);
  const folded = $derived(base.length === 0 && !assisting);
  let chosen = $state<string | null>(null);
  // Set by a section chosen (or arrived) while the assistant is open: the assistant folds, and that section stays the one open.
  let keep = false;
  // The state shown after the title: the step of the answer being written, else the count of exchanges when the block is folded.
  const assistantState = $derived.by(() => {
    const live = assistant.live;
    if (live) return live.tool ? t('assistant.calling', { tool: live.tool }) : live.steps.length || live.text ? t('assistant.writing') : t('assistant.thinking');
    const n = assistant.messages.filter((m) => m.role === 'user').length;
    return n && !assisting ? tn('assistant.exchanges', n) + (assistant.messages.at(-1)?.failed ? ` · ${t('assistant.failed')}` : '') : '';
  });
  const opened = $derived(assisting ? 'assistant' : chosen && base.includes(chosen) ? chosen : base[0]);
  // An object that is clicked shows its detail, whatever section was open before it (the advice, opened by hand, stays folded under it),
  // but never while a gesture is under way: the preview comes first (rule 20), its reminder is open and the detail is a title under it.
  // A gesture that arrives, or a detail that appears after the mount, folds the assistant; a detail already there at the mount does not.
  let hadDetail = false;
  let hadPreview = false;
  let first = true;
  // A detail that shows up while nobody has clicked or typed on the screen since it was mounted comes from the data (a late load, the
  // screen an answer opened): it does not fold the assistant. Only an object clicked, out of the assistant block, does.
  let touched = false;
  let wasAssisting = false;
  // « A click or a key out of the block since the assistant is open »: reset at each opening, after the click that opened it. Closed, the
  // open section is the first of the column again, unless a section was chosen to close it.
  $effect(() => {
    const now = assisting;
    if (now && !wasAssisting) touched = false;
    if (!now && wasAssisting && !keep) chosen = null;
    if (!now) keep = false;
    wasAssisting = now;
  });
  $effect(() => {
    const on = (e: Event) => {
      if (!(e.target instanceof Node && block?.contains(e.target))) touched = true;
    };
    window.addEventListener('pointerdown', on, true);
    window.addEventListener('keydown', on, true);
    return () => {
      window.removeEventListener('pointerdown', on, true);
      window.removeEventListener('keydown', on, true);
    };
  });
  $effect(() => {
    const has = !!droite;
    const gesture = !!apercu;
    const arrived = (gesture && !hadPreview) || (has && !hadDetail && !gesture && touched);
    if (gesture && !hadPreview) chosen = 'apercu';
    else if (has && !hadDetail && !gesture) chosen = 'detail';
    if (arrived && !first)
      untrack(() => {
        keep = assistant.open;
        assistant.toggle(false);
      });
    hadDetail = has;
    hadPreview = gesture;
    first = false;
  });
  function choose(id: string) {
    chosen = id;
    keep = assistant.open;
    if (assistant.open) assistant.toggle(false);
  }
  // Under 800 px the column is under the page: opening the assistant scrolls to it.
  let block = $state<HTMLElement | null>(null);
  let seen = false;
  $effect(() => {
    const open = assisting;
    if (open && seen && window.innerWidth <= 800) tick().then(() => block?.scrollIntoView({ block: 'start' }));
    seen = true;
  });
</script>

{#if assisting && !folded}<div class="reserve" aria-hidden="true"></div>{/if}
<aside class="droite" class:large class:folded class:assisting data-testid="side-panel" aria-label={t('frame.panel.label')}>
  {#if folded}
    <span class="vert">{t('frame.todo')}</span>
  {:else}
    {#if apercu}
      <section data-testid="side-preview">
        <button type="button" class="titre" aria-expanded={opened === 'apercu'} onclick={() => choose('apercu')}>{t('frame.preview')}</button>
        {#if opened === 'apercu'}{@render apercu()}{/if}
      </section>
    {/if}
    {#if droite}
      <section data-testid="side-detail">
        {#if detailSansTitre && !assisting}
          {@render droite()}
        {:else}
          <button type="button" class="titre" aria-expanded={opened === 'detail'} onclick={() => choose('detail')}>{t('frame.detail')}</button>
          {#if opened === 'detail'}{@render droite()}{/if}
        {/if}
      </section>
    {/if}
    {#if advice.length}
      <section data-testid="side-todo">
        <button type="button" class="titre" aria-expanded={opened === 'todo'} onclick={() => choose('todo')}>{t('frame.todo')}{#if opened !== 'todo'}<span class="etat" data-testid="side-todo-count">{tn('frame.todo', advice.length)}</span>{/if}</button>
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
    {#if hasAssistant}
      <section class="assistant" class:open={assisting} data-testid="side-assistant" bind:this={block}>
        <button type="button" class="titre" aria-expanded={assisting} onclick={() => assistant.toggle()} data-testid="side-assistant-title"><span aria-hidden="true">✦</span> {t('assistant.title')}{#if assistantState}<span class="etat" data-testid="side-assistant-state">{assistantState}</span>{/if}</button>
        {#if assisting}<AssistantPanel />{/if}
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
    /* dvh: what the window really shows. On a phone, and on its desktop mode, 100vh counts the bars of the browser: the bottom of the
       column, where the input of the assistant sits, fell under the window. The line above stays for a browser without dvh. */
    height: calc(100dvh - var(--sticky-top) - var(--foot-h, 0px));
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
  .droite.assisting {
    width: var(--assist-w);
    overflow: hidden;
  }
  /* The assistant open takes the room that is left: only its list scrolls, the input stays at the bottom. */
  section.assistant.open {
    flex: 1;
    min-height: 0;
  }
  .reserve {
    display: none;
  }
  .droite.folded {
    width: 40px;
    padding: var(--s2);
    align-items: center;
  }
  /* Under 1100 px the open assistant is laid over the page, under line 1 of the header; the flow keeps 40 px. */
  @media (max-width: 1100px) {
    .droite.assisting {
      position: fixed;
      top: var(--sticky-top);
      right: 0;
      z-index: 25;
      max-width: 100vw;
      /* Over the page, the column is opaque: the frame is see-through on the mesh. */
      background: var(--surface);
      box-shadow: var(--shadow-3);
    }
    .reserve {
      display: block;
      flex: none;
      width: 40px;
    }
  }
  /* On a narrow width the column does not stand beside the page (it would leave it 95 px): it goes under it, in the flow. */
  @media (max-width: 800px) {
    .droite,
    .droite.large,
    .droite.folded,
    .droite.assisting {
      position: static;
      width: auto;
      height: auto;
      max-width: none;
      border-left: none;
      border-top: 1px solid var(--border);
    }
    .reserve {
      display: none;
    }
    section.assistant.open {
      /* No taller than what the phone really shows between the lines of the header and the time bar (dvh: without the bars of the browser),
         or its input falls out of view. */
      min-height: min(70vh, calc(100dvh - var(--sticky-top) - var(--foot-h, 0px) - var(--s4)));
      /* Brought into view under the lines of the header, which stay at the top. */
      scroll-margin-top: var(--sticky-top);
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
  .titre {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    max-width: 100%;
  }
  .etat {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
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
