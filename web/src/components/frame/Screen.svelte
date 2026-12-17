<script module lang="ts">
  // The first screen of the page keeps the focus where it is; the ones after it (a navigation) hand it to the current link of line 2.
  let drawn = false;
</script>

<script lang="ts">
  // A screen in the frame: line 2 (the screens of its domain), the header (title and its help bubble, the state pill, the actions),
  // the body and the column on the right. What comes from the cluster (not from the screen) is read in the Svelte context that
  // `pages/Cluster.svelte` sets. A page that is not yet rewritten is shown as it is, in `children`.
  import { getContext, tick, type Snippet } from 'svelte';
  import Crumbs from '../Crumbs.svelte';
  import Info from '../Info.svelte';
  import PlanReminder from '../PlanReminder.svelte';
  import SidePanel from './SidePanel.svelte';
  import StatePill from './StatePill.svelte';
  import SubMenu, { CURRENT } from './SubMenu.svelte';
  import { apercu } from '../../lib/apercu.svelte';
  import { CLUSTER_CONTEXT, frameBandes, type ClusterContext, type Etat } from '../../lib/frame.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { ecrans, menuOf } from '../../lib/tree';

  let {
    id,
    etat,
    aide,
    fil,
    titre,
    volets,
    actions,
    droite,
    droiteSansTitre = false,
    children,
  }: {
    /** The line of the table of the tree: domain, parent screen, default title. */
    id: string;
    etat?: Etat;
    /** The text of the bubble of the title. */
    aide?: string;
    /** The levels under the screen, from the cluster down; the last one is where one is (its `href` is not used). */
    fil?: { label: string; href: string; type?: string; objet?: boolean; partie?: boolean }[];
    /** Replaces the title of the table; an empty one says that the page has its own `h1`. */
    titre?: Snippet;
    /** Line 2, after « Écran ▾ ». */
    volets?: Snippet;
    actions?: Snippet;
    /** The detail of the object that was clicked. */
    droite?: Snippet;
    /** The column on the right brings its own title: no « Détail » above it. */
    droiteSansTitre?: boolean;
    children?: Snippet;
  } = $props();

  const ctx = getContext<ClusterContext | undefined>(CLUSTER_CONTEXT);
  // The pills of the cluster (declared operation, versions) stand beside the title; their sentence and link head « Que faire ? ».
  const bandes = $derived([frameBandes.operation, frameBandes.versions].filter((b) => b !== undefined));
  const lateral = $derived<Etat | undefined>(
    bandes.length
      ? {
          niveau: etat?.niveau ?? 'mute',
          texte: etat?.texte ?? '',
          conseils: [...bandes.map((b) => ({ texte: b.ligne.texte, texteTestid: b.ligne.testid, href: b.lien.href, lien: b.lien.texte, testid: b.lien.testid })), ...(etat?.conseils ?? [])],
        }
      : etat,
  );
  const ecran = $derived(ecrans.find((e) => e.id === id));
  // The entries of line 2 are those of a cluster; line 2 itself is there as soon as it has entries or panes.
  const menu = $derived(ctx && ecran ? menuOf(ecran.domaine, ctx.offre ?? {}) : []);
  // An object (a topic, a group, a broker, a host…) is a screen with its own title, its path and its panes (a settings page has no path): its panes leave line 2 for the line of the object.
  // The page says which level of its path is the object (`objet` of the level): the screens with panes, and a rack, which has none.
  const dernier = $derived(fil && fil.length > 0 ? fil[fil.length - 1] : undefined);
  const objet = $derived(!!titre && !!dernier && (!!volets || !!dernier.objet || !!dernier.partie));
  // The screens of Exploitation and Organisation that have panes (alerts, operations, security) are not objects, but they are laid out like them: line 2 keeps
  // the entries of the domain in view, and the panes (the 3rd level) stand on line 3, with the title and the actions.
  const tertiaire = $derived(!objet && !!volets && !!ecran && (ecran.domaine === 'exploitation' || ecran.domaine === 'organisation') && menu.length > 0);
  const avecOnglets = $derived(objet || tertiaire);
  const ligne2 = $derived(menu.length > 0 || (!!volets && !objet));
  const courant = $derived(ecran?.parent ?? id);
  // The screens whose column is 320 px wide (the table of the tree).
  const LARGE = new Set(['alertes', 'evenements', 'reassignations', 'brokers', 'rack', 'machine', 'connect', 'rejeux', 'securite', 'parc', 'sante', 'courriers', 'equipes', 'fiches']);
  // The header wraps under 800 px only; above, the crumbs are cut by an ellipsis.
  let root = $state<HTMLDivElement | null>(null);
  let entete = $state<HTMLDivElement | null>(null);
  // The last level of the path is dropped when the page says it is the object (the h1 names it); a partition or the topic of a crossing stays.
  const gardeDernier = $derived(!!dernier && !dernier.objet);
  // The header is one line of `--ln3-h`; where its row wraps (a narrow width, an identity and a bar too long for the line) the screen
  // gives its real height to the sums of the sticky stack, so the column and the tables stick where the header ends.
  let headH = $state(0);
  // `--ln3-min` of app.css, in pixels.
  const LN3 = 48;

  // The line of the object never wraps (above 800 px). What does not fit is given up in this order, measured on the line itself:
  // 1 the name is capped (its whole text in `title`), 2 the panes get compact, 3 the actions with an icon (the main one excepted) keep the icon only and the way up
  // loses its words, 4 the way up is its icon alone, 5 the main action keeps its icon too, 6 the last resort (everything shrinks and is cut). The labels go in `title`.
  $effect(() => {
    const line = entete;
    if (!line || !avecOnglets) return;
    const narrow = window.matchMedia('(max-width: 800px)');
    const MARK = 'data-fit-title';
    let frame = 0;
    const fit = () => {
      frame = 0;
      // Titles put by an earlier pass are taken back before measuring again.
      line.querySelectorAll(`[${MARK}]`).forEach((el) => {
        el.removeAttribute('title');
        el.removeAttribute(MARK);
      });
      let n = 0;
      if (!narrow.matches) {
        for (; n <= 6; n++) {
          line.dataset.n = String(n);
          if (line.scrollWidth <= line.clientWidth + 1) break;
        }
        n = Math.min(n, 6);
      }
      line.dataset.n = String(n);
      const h1 = line.querySelector<HTMLElement>('h1');
      if (h1 && h1.scrollWidth > h1.clientWidth + 1 && !h1.querySelector('[title]') && !h1.title) {
        h1.title = (h1.textContent ?? '').trim();
        h1.setAttribute(MARK, '');
      }
      if (n >= 3) {
        for (const a of line.querySelectorAll<HTMLElement>('.actions .act, .actions button, .actions a.act, .fil .up, .actions [data-testid="actions-past"]')) {
          // Nothing on what already has its bubble (`tip` sets `aria-description`), nor on the main action while it keeps its words.
          if (a.title || a.hasAttribute('aria-description') || (n < 5 && a.classList.contains('primary'))) continue;
          const word = (a.getAttribute('aria-label') ?? a.textContent ?? '').trim();
          if (!word) continue;
          a.title = word;
          a.setAttribute(MARK, '');
        }
      }
    };
    const later = () => {
      if (!frame) frame = requestAnimationFrame(fit);
    };
    const size = new ResizeObserver(later);
    size.observe(line);
    const content = new MutationObserver(later);
    content.observe(line, { childList: true, subtree: true, characterData: true });
    narrow.addEventListener('change', later);
    void document.fonts?.ready.then(later);
    later();
    return () => {
      if (frame) cancelAnimationFrame(frame);
      size.disconnect();
      content.disconnect();
      narrow.removeEventListener('change', later);
    };
  });

  // After a navigation the current element of line 2 takes the focus back. A page may draw its panes after its data, or draw them again: until the
  // first gesture of the user, an observer of the screen puts the focus on the current element as soon as there is one and again if it left.
  let lastId: string | undefined;
  let wanted = false;
  $effect(() => {
    if (id !== lastId) {
      lastId = id;
      wanted = drawn;
      drawn = true;
    }
    const screen = root;
    if (!wanted || !screen || !(ligne2 || avecOnglets)) return;
    const place = () => {
      if (!wanted) return;
      // On an object the panes are in its line: the current tab; otherwise the current entry of line 2.
      const tabs = avecOnglets ? screen.querySelector<HTMLElement>('[data-testid="object-tabs"]') : null;
      const el = (tabs ?? screen.querySelector<HTMLElement>('[data-testid="menu-band"]'))?.querySelector<HTMLElement>(CURRENT);
      // Never take the focus from a control of the screen that holds it on purpose (a field focused by the page): only from line 2 or from outside
      // the screen (nowhere, line 1, the link that was followed).
      const held = document.activeElement;
      // Focus already on the current element of line 2 while the panes of the object are not drawn yet stays there: the panes drawn later do not take it away.
      const band = (tabs ?? screen.querySelector<HTMLElement>('[data-testid="menu-band"]'));
      const menuBand = screen.querySelector<HTMLElement>('[data-testid="menu-band"]');
      const free = !held || !screen.contains(held) || !!band?.contains(held) || !!menuBand?.contains(held);
      if (el && held !== el && free) el.focus({ preventScroll: true });
    };
    const stop = () => {
      wanted = false;
      watch.disconnect();
    };
    const watch = new MutationObserver(place);
    watch.observe(screen, { childList: true, subtree: true, attributes: true, attributeFilter: ['aria-pressed', 'aria-current', 'hidden'] });
    document.addEventListener('pointerdown', stop, true);
    document.addEventListener('keydown', stop, true);
    void tick().then(place);
    return () => {
      watch.disconnect();
      document.removeEventListener('pointerdown', stop, true);
      document.removeEventListener('keydown', stop, true);
    };
  });
</script>

{#snippet rappel()}{#if apercu.rappel}<PlanReminder rappel={apercu.rappel} />{/if}{/snippet}

<div class="screen" class:solo={!ligne2} bind:this={root} style:--ln3-h={headH > LN3 + 1 ? `${headH}px` : null} data-testid="screen" data-screen={id}>
  {#if ligne2}
    <SubMenu ecrans={menu} {courant} cluster={ctx?.cluster ?? ''} alertCount={ctx?.alertCount} pending={ctx?.pending} volets={avecOnglets ? undefined : volets} />
  {/if}
  <div class="entete" class:solo={!ligne2} class:objet={avecOnglets} bind:offsetHeight={headH} bind:this={entete} data-n="0">
    {#if objet}
      <!-- The name stands once, after the way back up: the last level of the trail is the object itself. -->
      {#if dernier && (gardeDernier || fil!.length > 1)}
        <div class="fil">
          <Crumbs trail={fil!.slice(-2, -1)} current={gardeDernier ? dernier.label : undefined} currentType={gardeDernier ? dernier.type : undefined} compact bare={!!dernier.partie} />
        </div>
      {/if}
    {:else if fil && fil.length > 0}
      <div class="fil">
        <Crumbs trail={fil.slice(0, -1)} current={fil[fil.length - 1].label} currentType={fil[fil.length - 1].type} />
      </div>
    {/if}
    <!-- The title of the page follows the crumbs when it has both (a rack, a machine); without a title of its own, the crumbs stand for it. -->
    {#if titre}
      {@render titre()}
    {:else if !(fil && fil.length > 0) && ecran}
      <h1>{t(ecran.titre as Key)}</h1>
    {/if}
    {#if aide}<Info text={aide} />{/if}
    {#if avecOnglets && volets}<div class="onglets" data-testid="object-tabs">{@render volets()}</div>{/if}
    {#if etat}<StatePill niveau={etat.niveau} texte={etat.court ?? etat.texte} />{/if}
    {#each bandes as b (b.pill.testid)}<StatePill niveau="warn" texte={b.pill.titre} testid={b.pill.testid} />{/each}
    <span class="spacer"></span>
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>
  <div class="corps">
    <div class="contenu">{@render children?.()}</div>
    <SidePanel etat={lateral} apercu={apercu.rappel ? rappel : undefined} {droite} large={LARGE.has(id)} detailSansTitre={droiteSansTitre} />
  </div>
</div>

<style>
  .screen {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  /* Without line 2 (neither entries nor panes) the header sticks right under line 1: the sums of app.css read 0 for line 2. */
  .screen.solo {
    --ln2-h: 0px;
  }
  .entete {
    position: sticky;
    top: calc(var(--menu-top) + var(--ln2-h));
    z-index: 18;
    display: flex;
    align-items: center;
    gap: var(--s3);
    /* The height of one line, whatever the screen measured (`--ln3-h` follows a header that wraps). */
    min-height: var(--ln3-min);
    padding: 0 var(--s4);
    /* Opaque, of the colour of the page (see SubMenu): what scrolls under the line is not read through it. */
    background: var(--bg);
  }
  /* The line of an object: the way up, the name, the panes, the state, the actions; one row, never wrapped. */
  .entete.objet {
    gap: var(--s3);
  }
  @media (min-width: 801px) {
    .entete.objet {
      flex-wrap: nowrap;
    }
  }
  .entete.objet > :global(*) {
    flex: none;
  }
  .entete.objet .spacer {
    flex: 1 1 0;
    min-width: 0;
  }
  .entete.objet :global(h1) {
    flex: none;
    max-width: var(--nom-max, 36ch);
    font-size: var(--t3);
  }
  .entete.objet .onglets :global(.tabs) {
    flex-wrap: nowrap;
  }
  .entete.objet .actions {
    align-self: center;
    flex-wrap: nowrap;
    gap: var(--s1);
  }
  .entete.objet .actions :global(.bar) {
    flex-wrap: nowrap;
    gap: var(--s1);
  }
  .entete.objet .actions :global(.sep) {
    display: none;
  }
  /* The rule of the fold, measured by the script above. */
  :global(.entete.objet[data-n='1']) {
    --nom-max: 22ch;
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) {
    --nom-max: 22ch;
    gap: var(--s2);
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) .onglets :global(a) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) .onglets :global(.n) {
    display: none;
  }
  /* Step 3: the actions with an icon, the main one excepted, keep the icon only (the text of the button is taken out of the line; one without icon keeps its words). */
  :global(.entete.objet:is([data-n='3'], [data-n='4'])) .actions :global(.act:has(svg):not(.primary)),
  :global(.entete.objet:is([data-n='5'], [data-n='6'])) .actions :global(.act:has(svg)) {
    box-sizing: border-box;
    width: calc(var(--s2) * 2 + 14px);
    justify-content: flex-start;
    overflow: hidden;
    gap: var(--s3);
    padding: 0 var(--s2);
  }
  /* Steps 3 to 5: the way up loses its words « Zoom out: » then its name; the name of the object and its panes never shrink, only the way up does. */
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'])) > :global(.fil) {
    flex: 0 1 auto;
    min-width: 7.5rem;
  }
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) .fil :global(.lead) {
    display: none;
  }
  :global(.entete.objet:is([data-n='4'], [data-n='5'])) > :global(.fil) {
    flex: none;
    min-width: 0;
  }
  :global(.entete.objet:is([data-n='4'], [data-n='5'], [data-n='6'])) .fil :global(.dest) {
    display: none;
  }
  /* The past date: the sentence of the actions is cut down to a clock, its whole text in `title`. */
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) .actions :global([data-testid='actions-past']) {
    flex: none;
    width: 30px;
    height: 30px;
    margin: 0;
    overflow: hidden;
    white-space: nowrap;
    text-indent: 40px;
    background: var(--muted);
    -webkit-mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='9'/%3E%3Cpath d='M12 7v5l3.5 2'/%3E%3C/svg%3E") center / 16px no-repeat;
    mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='9'/%3E%3Cpath d='M12 7v5l3.5 2'/%3E%3C/svg%3E") center / 16px no-repeat;
  }
  /* On paper and with forced colours a mask is not drawn: the sentence comes back. */
  @media print, (forced-colors: active) {
    :global(.entete.objet) .actions :global([data-testid='actions-past']) {
      width: auto;
      height: auto;
      text-indent: 0;
      background: none;
      -webkit-mask: none;
      mask: none;
    }
  }
  /* Step 6, the last resort: the way up and the name give way, cut by an ellipsis, and what still does not fit is cut at the edge of the line. */
  :global(.entete.objet[data-n='6']) {
    overflow: hidden;
  }
  :global(.entete.objet[data-n='6']) > :global(.fil),
  :global(.entete.objet[data-n='6']) > :global(h1) {
    flex: 0 1 auto;
    min-width: 2.6rem;
  }
  /* Last resort again: the panes shrink too and are cut at their own edge; the bar keeps its icons and is not cut. */
  :global(.entete.objet[data-n='6']) .onglets {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    flex-wrap: nowrap;
    white-space: nowrap;
  }
  /* A button with words and no icon is cut as well, its whole text in `title`. */
  :global(.entete.objet[data-n='6']) .actions :global(.act:not(:has(svg))) {
    max-width: 14ch;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  @media (max-width: 800px) {
    .entete {
      flex-wrap: wrap;
    }
  }
  .entete :global(h1) {
    margin: 0;
    white-space: nowrap;
    /* A title too long for the line is cut by an ellipsis, never wrapped, never pushing the bar out of the page. */
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--t4);
    font-weight: 600;
  }
  /* The crumbs take the place of the title, on one line: what does not fit is cut by an ellipsis before the pill and the actions. */
  .fil {
    flex: 0 1 auto;
    /* The zoom keeps its icon whatever the line: its minimum width and the gap that follows it. */
    min-width: 4rem;
  }
  .fil :global(.crumbs) {
    flex-wrap: nowrap;
    margin: 0;
    min-width: 0;
  }
  /* The zoom is the first to give way: it shrinks down to its icon, its words cut by an ellipsis, before the title or the pill. */
  .fil :global(.up) {
    flex: 0 1 auto;
    min-width: 2.6rem;
    overflow: hidden;
    white-space: nowrap;
  }
  .fil :global(.up > span) {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The words « Zoom out: » are not cut: the name of the destination alone gives way. */
  .fil :global(.up > .lead:not(:last-child)) {
    flex: none;
  }
  .fil :global(.trail) {
    display: block;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .fil :global(.trail > *) {
    margin-right: var(--s1);
  }
  .spacer {
    flex: 1;
  }
  .actions {
    /* The bar fills the row of the header whatever its buttons: its top is the same on every screen. */
    align-self: stretch;
    /* Alone on the second line of a header that wraps, the bar keeps the right edge. */
    margin-left: auto;
    display: flex;
    flex-wrap: wrap;
    align-items: stretch;
    gap: var(--s2);
  }
  /* Above 800 px the bar keeps one row: the crumbs and the zoom, cut by their ellipsis, give way to it, never the title of a sheet. */
  @media (min-width: 801px) {
    .entete .actions {
      flex-wrap: nowrap;
      flex-shrink: 0;
    }
  }
  .corps {
    display: flex;
    align-items: flex-start;
    min-width: 0;
  }
  @media (max-width: 800px) {
    .corps {
      flex-direction: column;
      align-items: stretch;
    }
  }
  .contenu {
    flex: 1;
    min-width: 0;
    /* The page brings its own side margins (main): a second one here would take 32 px of width from every screen. */
    padding: var(--s3) 0 0;
  }
  /* Beside the column of the right the content keeps a margin of its own: the last tile of a strip did touch the border of the column. */
  @media (min-width: 801px) {
    .contenu {
      padding-right: var(--s3);
    }
  }
  /* A page starts at the top of the content: no margin of its own over its first element. */
  .contenu > :global(:first-child) {
    margin-top: 0;
  }
</style>
