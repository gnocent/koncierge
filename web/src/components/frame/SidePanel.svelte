<script lang="ts">
  // The column on the right: always drawn, stuck between the header and the foot. Empty, it is the folded rail « Que faire ? » of 40 px;
  // with something to show it opens (260 px on every screen), and shows in the order of rule 20 the preview of an
  // action, the detail of the object that was clicked, « Que faire ? ». The most urgent section is open, the others are only a title. Under
  // them, the foot of the screen (the buttons that take, annotate, export): alone, it opens the column; the open assistant hides it.
  import { inSight } from '../../lib/inSight';
  import { justClicked } from '../../lib/justClicked';
  import { tick, untrack, type Snippet } from 'svelte';
  import AssistantPanel from '../AssistantPanel.svelte';
  import Named from './Named.svelte';
  import See from './See.svelte';
  import Ways from './Ways.svelte';
  import { assistant } from '../../lib/assistant.svelte';
  import { router } from '../../lib/router.svelte';
  import { scrollFade } from '../../lib/scrollFade';
  import { session } from '../../lib/session.svelte';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Etat } from '../../lib/frame.svelte';
  import type { Way } from '../../lib/ways';

  let {
    etat,
    apercu,
    droite,
    detailSansTitre = false,
    pied,
    conseilsEnTete = false,
    liens,
    voies,
  }: {
    etat?: Etat;
    /** The preview of an action (lot G). */
    apercu?: Snippet;
    /** The detail of the object that was clicked. */
    droite?: Snippet;
    /** The detail has a title of its own: no button « Détail » (it stays open, whatever else is in the column), but under the open
     *  assistant, where it folds to the button like the others: left open, it took the whole column and left the assistant no height. */
    detailSansTitre?: boolean;
    /** The foot of the column: a row of buttons, always in sight. */
    pied?: Snippet;
    /** « Que faire ? » heads the column and stays open, the detail of the object is under it without a title, then the links and the assistant.
     *  Only the preview of an action stands above; the open assistant folds the others as usual. */
    conseilsEnTete?: boolean;
    /** The ways out of the screen (another view of the object), above the assistant; with `conseilsEnTete` only. */
    liens?: Snippet;
    /** The same ways as data, drawn as one box at the foot, under `liens`. */
    voies?: Way[];
  } = $props();

  const advice = $derived(etat?.conseils ?? []);
  // What « Que faire ? » says without advice. « Nothing to do » is for a screen that was read and judged good, never for one that read nothing.
  const rest = $derived(router.query.get('at') ? t('frame.todo.past') : etat?.rien ?? t(!etat ? 'frame.todo.unread' : etat.niveau === 'ok' ? 'frame.todo.none' : 'frame.todo.noAdvice'));
  const base = $derived([apercu ? 'apercu' : '', droite ? 'detail' : '', advice.length ? 'todo' : ''].filter(Boolean));
  // The assistant is the last block of the column, once it is configured. A column with nothing else to say stays the rail while the
  // assistant is closed (the button of the header opens it there).
  const hasAssistant = $derived(!!session.info?.assistant?.panel);
  // While the assistant is open it is the open block, whatever screen comes under it (an answer that navigates keeps it open).
  const assisting = $derived(hasAssistant && assistant.open);
  const folded = $derived(!conseilsEnTete && base.length === 0 && !assisting && !pied && !voies?.length && !liens);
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
  // A detail that shows up without a click or a key just made comes from the data (a late load, the screen an answer opened): it does
  // not fold the assistant. Only an object clicked, out of the assistant block, does.
  let touchedAt = 0;
  let wasAssisting = false;
  // The click that opened the assistant shows nothing under it. Closed, the
  // open section is the first of the column again, unless a section was chosen to close it.
  $effect(() => {
    const now = assisting;
    if (now && !wasAssisting) touchedAt = 0;
    if (!now && wasAssisting && !keep) chosen = null;
    if (!now) keep = false;
    wasAssisting = now;
  });
  $effect(() => {
    const on = (e: Event) => {
      if (e.target instanceof Node && block?.contains(e.target)) return;
      // Escape silences the answer or closes something: it chooses no object.
      if (e instanceof KeyboardEvent && e.key === 'Escape') return;
      touchedAt = Date.now();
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
    const arrived = (gesture && !hadPreview) || (has && !hadDetail && !gesture && justClicked(touchedAt, Date.now()));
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
  // A screen that always draws an object shows another one when it is clicked: no detail appears, the object of the address changes. Right
  // after a click or a key out of the block, it folds the assistant too, or the click would show nothing.
  const object = $derived(router.query.get('lu') ?? '');
  let before = untrack(() => object);
  $effect(() => {
    const changed = object !== before;
    before = object;
    if (changed && object && droite && !apercu && justClicked(touchedAt, Date.now()))
      untrack(() => {
        if (!assistant.open) return;
        keep = true;
        chosen = 'detail';
        assistant.toggle(false);
      });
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

{#snippet preview()}
  {#if apercu}
    <section data-testid="side-preview">
      <button type="button" class="titre" aria-expanded={conseilsEnTete ? !assisting : opened === 'apercu'} onclick={() => choose('apercu')}>{t('frame.preview')}</button>
      {#if conseilsEnTete ? !assisting : opened === 'apercu'}{@render apercu()}{/if}
    </section>
  {/if}
{/snippet}

{#snippet objet()}
  {#if droite}
    <section data-testid="side-detail">
      {#if (detailSansTitre || conseilsEnTete) && !assisting}
        {@render droite()}
      {:else}
        <button type="button" class="titre" aria-expanded={opened === 'detail'} onclick={() => choose('detail')}>{t('frame.detail')}</button>
        {#if opened === 'detail'}{@render droite()}{/if}
      {/if}
    </section>
  {/if}
{/snippet}

{#snippet todo()}
  {@const head = conseilsEnTete && !assisting}
  {#if advice.length || conseilsEnTete}
    <section data-testid="side-todo">
      {#if head}
        <h2 class="titre ouvert">{t('frame.todo')}</h2>
      {:else}
        <button type="button" class="titre" aria-expanded={opened === 'todo'} onclick={() => choose('todo')}>{t('frame.todo')}{#if opened !== 'todo' && advice.length}<span class="etat" data-testid="side-todo-count">{tn('frame.todo', advice.length)}</span>{/if}</button>
      {/if}
      {#if head && !advice.length}
        <p class="rien">{rest}</p>
      {:else if head || opened === 'todo'}
        <ul>
          {#each advice as c, i (i)}
            <li>
              <span data-testid={c.texteTestid} use:tip={c.bulle}><Named text={c.texte} names={c.gras} /></span>
              {#if c.action || c.href}
                <div class="faire">
                  {#if c.action}
                    <button type="button" class="act" data-go onclick={c.action.run} data-testid={c.testid}>{c.action.texte}</button>
                  {/if}
                  {#if c.href}
                    <See href={c.href} testid={c.action ? undefined : c.testid} {...c.voir} />
                  {/if}
                </div>
              {/if}
              {#if c.suite}{@render c.suite()}{/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}
{/snippet}

{#if assisting && !folded}<div class="reserve" aria-hidden="true"></div>{/if}
<aside class="droite" data-anchor="colonne" class:folded class:assisting class:tete={conseilsEnTete} data-testid="side-panel" aria-label={t('frame.panel.label')}>
  {#if folded}
    <span class="vert">{t('frame.todo')}</span>
  {:else}
    <div class="scroll" use:scrollFade use:inSight>
    {@render preview()}
    {#if conseilsEnTete}
      {@render todo()}
      {@render objet()}
    {:else}
      {@render objet()}
      {@render todo()}
    {/if}
    </div>
    <!-- The box of the links of the object comes here (see lib/foot.ts). -->
    <div class="foot-host" data-foot hidden={assisting}>{#if conseilsEnTete}{@render liens?.()}{/if}</div>
    {#if voies?.length && !assisting}
      <div class="voies" data-testid="side-links"><Ways ways={voies} /></div>
    {/if}
    {#if hasAssistant}
      <section class="assistant" class:open={assisting} data-testid="side-assistant" bind:this={block}>
        <button type="button" class="titre" aria-expanded={assisting} onclick={() => assistant.toggle()} data-testid="side-assistant-title"><span aria-hidden="true">✦</span> {t('assistant.title')}{#if assistantState}<span class="etat" data-testid="side-assistant-state">{assistantState}</span>{/if}</button>
        {#if assisting}<AssistantPanel />{/if}
      </section>
    {/if}
    {#if pied && !assisting}
      <div class="pied" data-testid="side-foot">{@render pied()}</div>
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
    padding: var(--s4) var(--s4) 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    border-left: 1px solid var(--border);
    background: var(--frame);
    backdrop-filter: var(--frame-blur);
  }
  .droite.assisting {
    width: var(--assist-w);
  }
  /* What the column says scrolls in its own place, down to its foot: nothing goes under the buttons. Its bar stands at the edge of the column. */
  .scroll {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    margin-right: calc(-1 * var(--s4));
    padding: 0 var(--s4) var(--s2) 0;
    overflow: hidden auto;
  }
  .scroll > :global(*) {
    flex: none;
  }
  .assisting .scroll {
    flex: 0 1 auto;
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
  /* A form too tall for the column has the place of the boxes of the foot until it closes. */
  .droite:has(.scroll :global([data-tall])) > :is(.foot-host, .voies) {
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
    .droite.assisting {
      position: static;
      width: auto;
      height: auto;
      max-width: none;
      border-left: none;
      border-top: 1px solid var(--border);
    }
    /* With nothing to say, there is no rail to draw under the page. */
    .droite.folded {
      display: none;
    }
    .scroll,
    .assisting .scroll {
      margin-right: 0;
      padding-right: 0;
      overflow: visible;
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
  /* The way to the map, the assistant and the foot: under what scrolls, always in sight. */
  .assistant:not(.open) {
    flex: none;
    padding-bottom: var(--s3);
  }
  .pied {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
    padding: var(--s3) 0 var(--s4);
    border-top: 1px solid var(--border);
  }
  /* The buttons the screen gives: no frame, the word in the ink of the accent (not what their boxes hold). */
  .pied :global(.xp) {
    display: flex;
  }
  .pied :global(.act) {
    gap: var(--s1);
    padding: 0;
    background: none;
    color: var(--text);
    font-weight: 500;
  }
  .pied :global(.act:disabled) {
    color: var(--muted);
  }
  /* Pressed: its form is open. The ring of the pill would cut the drawing, there is no padding here. */
  .pied :global(.act.act[aria-pressed='true']) {
    background: var(--accent-soft);
    box-shadow: 0 0 0 4px var(--accent-soft);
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
    margin: 0;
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
  .titre.ouvert {
    color: var(--text);
    cursor: default;
  }
  .rien {
    margin: 0;
    font-size: var(--t2);
  }
  /* Headed by the advice: a rule between the parts; the links and the assistant at the foot, their words in the ink of the accent. */
  .tete section[data-testid='side-detail'] {
    padding-top: var(--s3);
    border-top: 1px solid var(--border);
  }
  .faire {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin-top: var(--s1);
  }
  /* What is done from the column: one light pill, never a filled one. */
  .scroll :global(.act) {
    min-height: 28px;
    height: auto;
    padding: var(--s1) var(--s3);
    font-size: var(--t2);
    line-height: 1.35;
    text-align: start;
    white-space: normal;
  }
  .scroll :global(.act.primary) {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .foot-host:not(:empty) {
    flex: none;
    padding: 0 0 var(--s2);
  }
  .voies {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: 0 0 var(--s2);
  }
  .tete .assistant:not(.open) .titre {
    color: var(--accent);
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
  /* A finger's height on a phone: after the sizes above, which it replaces. */
  @media (max-width: 800px) {
    .scroll :global(.act),
    .pied :global(.act) {
      min-height: 40px;
      height: auto;
    }
  }
</style>
