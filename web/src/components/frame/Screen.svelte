<script module lang="ts">
  // The first screen of the page keeps the focus where it is; the ones after it (a navigation) hand it to the current link of line 2.
  let drawn = false;
</script>

<script lang="ts">
  // A screen in the frame: line 2 (the screens of its domain), the header (title and its help bubble, the state pill, the actions),
  // the body and the column on the right. What comes from the cluster (not from the screen) is read in the Svelte context that
  // `pages/Cluster.svelte` sets. A page that is not yet rewritten is shown as it is, in `children`.
  import { flushSync, getContext, setContext, tick, type Snippet } from 'svelte';
  import Crumbs from '../Crumbs.svelte';
  import Expliquer from '../aide/Expliquer.svelte';
  import Critere from './Critere.svelte';
  import Info from '../Info.svelte';
  import PlanReminder from '../PlanReminder.svelte';
  import SidePanel from './SidePanel.svelte';
  import StatePill from './StatePill.svelte';
  import SubMenu, { CURRENT } from './SubMenu.svelte';
  import { explications } from '../../lib/aide';
  import { etapesDe, explicationDe } from '../../lib/aide/registre';
  import { apercu } from '../../lib/apercu.svelte';
  import { BAR_CUT, CLUSTER_CONTEXT, NAME_MAX, frameBandes, type BarCut, type ClusterContext, type Etat } from '../../lib/frame.svelte';
  import type { Critere as Reduced } from '../../lib/criteres';
  import { t, type Key } from '../../lib/i18n';
  import { pageMark } from '../../lib/pageMark';
  import { prefs } from '../../lib/prefs.svelte';
  import { router } from '../../lib/router.svelte';
  import { ecrans, menuOf } from '../../lib/tree';
  import type { Way } from '../../lib/ways';

  let {
    id,
    etat,
    aide,
    fil,
    titre,
    criteres = [],
    volets,
    ongletsAuTitre = false,
    actions,
    droite,
    droiteSansTitre = false,
    tient = false,
    pied,
    conseilsEnTete,
    liens,
    voies,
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
    /** The objects that reduce the screen, said after its title: what is under it is only theirs. */
    criteres?: Reduced[];
    /** Line 2, after « Écran ▾ ». */
    volets?: Snippet;
    actions?: Snippet;
    /** The detail of the object that was clicked. */
    droite?: Snippet;
    /** The column on the right brings its own title: no « Détail » above it. */
    droiteSansTitre?: boolean;
    /** The screen holds in the height of the window: its content is a column whose last element (a `Card`) takes the rest. */
    tient?: boolean;
    /** The panes of a screen of Data stand on the line of the title, as those of Exploitation do. */
    ongletsAuTitre?: boolean;
    /** The buttons at the foot of the column on the right. */
    pied?: Snippet;
    /** The column headed by « Que faire ? », with its links (see SidePanel): so it is for a screen that holds in the window. */
    conseilsEnTete?: boolean;
    liens?: Snippet;
    /** The ways out of the object of the page, as data (see SidePanel). */
    voies?: Way[];
    children?: Snippet;
  } = $props();

  const ctx = getContext<ClusterContext | undefined>(CLUSTER_CONTEXT);
  // The sentence and link of the pills of the cluster (declared operation, versions) head « Que faire ? »; one pill stands beside the title.
  const bandes = $derived([frameBandes.operation, frameBandes.versions].filter((b) => b !== undefined));
  const pilled = $derived(etat ? undefined : bandes[0]);
  const lateral = $derived<Etat | undefined>(
    bandes.length
      ? {
          niveau: etat?.niveau ?? 'mute',
          texte: etat?.texte ?? '',
          conseils: [...bandes.map((b) => ({ texte: b === pilled ? b.ligne.texte : `${b.pill.titre} · ${b.ligne.texte}`, texteTestid: b.ligne.testid, href: b.lien.href, lien: b.lien.texte, testid: b.lien.testid })), ...(etat?.conseils ?? [])],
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
  // A screen of Data asks for it (`ongletsAuTitre`).
  const tertiaire = $derived(!objet && !!volets && !!ecran && (ongletsAuTitre || ecran.domaine === 'exploitation' || ecran.domaine === 'organisation') && menu.length > 0);
  const avecOnglets = $derived(objet || tertiaire);
  const ligne2 = $derived(menu.length > 0 || (!!volets && !objet));
  const courant = $derived(ecran?.parent ?? id);
  const barCut = $state<BarCut>({ max: NAME_MAX });
  setContext(BAR_CUT, barCut);
  // The explanation of this screen, for this address: its button replaces the "i" of the title.
  const explication = $derived(explicationDe(explications, id, router.query));
  const etapesAide = $derived(explication ? etapesDe(explication, prefs.lang) : []);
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

  // The line of the object is one row above 800 px. What does not fit is given up in this order, measured on the line itself:
  // 1 the name is capped at 24 characters (its whole text in `title`), 2 the panes get compact, 3 the buttons (the main one excepted) lose their drawing, never their word, and
  // the way up loses its words, 4 the way up is its icon alone, 5 the main button loses its drawing too, 6 two rows: everything but the
  // actions in the order of the one row (panes and buttons at their own size, with their drawings; the way up without « Zoom out: »),
  // then the actions on the right,
  // at every step the names of the actions are whole while their row holds; otherwise the longest are cut first (a screen without panes knows only that),
  // 7 three rows, only when the first row of 6 does not hold in one line: name and state, then the panes (which scroll in their line
  // when they must), then the actions. Under 800 px it is 7 at once.
  $effect(() => {
    const line = entete;
    const spacer = line?.querySelector<HTMLElement>('.spacer');
    if (!line || !spacer) return;
    const tabbed = avecOnglets;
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
      const cutAt = (max: number) => flushSync(() => (barCut.max = max));
      // The longest cut that `holds`, between the usual one, which is the floor, and 80 characters, past any name of the catalogues.
      const whole = (holds: () => boolean) => {
        let low = NAME_MAX;
        let high = 80;
        cutAt(high);
        if (holds()) return;
        while (high - low > 1) {
          const mid = (low + high) >> 1;
          cutAt(mid);
          if (holds()) low = mid;
          else high = mid;
        }
        cutAt(low);
      };
      cutAt(NAME_MAX);
      if (!tabbed) {
        // The title and the crumbs give way before the spacer does: while it has some width, nothing is cut.
        if (!narrow.matches) whole(() => spacer.clientWidth > 0 && line.scrollWidth <= line.clientWidth + 1);
        content.takeRecords();
        return;
      }
      delete line.dataset.tight;
      // What runs over the padding at the right is not counted by `scrollWidth`: the edge of each box is measured too.
      const holds = () => {
        const css = getComputedStyle(line);
        const edge = line.getBoundingClientRect().right - parseFloat(css.borderRightWidth) - parseFloat(css.paddingRight);
        return line.scrollWidth <= line.clientWidth + 1 && [...line.children].every((el) => !el.getClientRects().length || el.getBoundingClientRect().right <= edge + 1);
      };
      let n = narrow.matches ? 7 : 0;
      for (; n < 6; n++) {
        line.dataset.n = String(n);
        if (holds()) break;
      }
      // Before a second row, tighter panes and buttons at step 5.
      if (n === 6) {
        line.dataset.n = '5';
        line.dataset.tight = '';
        if (holds()) n = 5;
        else delete line.dataset.tight;
      }
      line.dataset.n = String(n);
      // A destination that would be cut leaves the magnifier alone, its whole name in the bubble.
      const dest = n === 3 ? line.querySelector<HTMLElement>('.fil .dest') : null;
      if (dest && dest.scrollWidth > dest.clientWidth + 1) line.dataset.n = String((n = 4));
      // The first row of 6 holds when all its boxes share one band: the top of each is above the bottom of every other.
      if (n === 6) {
        const boxes = [...line.children]
          .filter((el) => !el.matches('.actions, .spacer') && el.getClientRects().length)
          .map((el) => el.getBoundingClientRect());
        if (Math.max(...boxes.map((b) => b.top)) >= Math.min(...boxes.map((b) => b.bottom))) line.dataset.n = String((n = 7));
      }
      // The row of the actions holds when its controls share one band. The longest names give way first: the length of the cut comes down.
      const actions = line.querySelector<HTMLElement>('.actions');
      if (n >= 6 && actions) {
        const oneRow = () => {
          const boxes = [...actions.querySelectorAll<HTMLElement>('button, a[href]')]
            .filter((el) => !el.closest('[role="dialog"], [popover]') && el.getClientRects().length)
            .map((el) => el.getBoundingClientRect());
          return line.scrollWidth <= line.clientWidth + 1 && Math.max(...boxes.map((b) => b.top)) < Math.min(...boxes.map((b) => b.bottom));
        };
        whole(oneRow);
      } else if (n < 6) whole(holds);
      const h1 = line.querySelector<HTMLElement>('h1');
      if (h1 && h1.scrollWidth > h1.clientWidth + 1 && !h1.querySelector('[title]') && !h1.title) {
        h1.title = (h1.textContent ?? '').trim();
        h1.setAttribute(MARK, '');
      }
      if (n >= 3) {
        for (const a of line.querySelectorAll<HTMLElement>('.fil .up, .actions [data-testid="actions-past"]')) {
          // Nothing on what already has its bubble (`tip` sets `aria-description`).
          if (a.title || a.hasAttribute('aria-description')) continue;
          const word = (a.getAttribute('aria-label') ?? a.textContent ?? '').trim();
          if (!word) continue;
          a.title = word;
          a.setAttribute(MARK, '');
        }
      }
      // Where the panes scroll in their line, the current one stays in sight.
      const tabs = line.querySelector<HTMLElement>('.onglets');
      const current = tabs?.querySelector<HTMLElement>(CURRENT);
      if (tabs && current && tabs.scrollWidth > tabs.clientWidth + 1) {
        const room = tabs.getBoundingClientRect();
        const at = current.getBoundingClientRect();
        if (at.left < room.left) tabs.scrollLeft -= room.left - at.left;
        else if (at.right > room.right) tabs.scrollLeft += at.right - room.right;
      }
      // The names this pass has just written are not a change to measure again.
      content.takeRecords();
    };
    const later = () => {
      if (!frame) frame = requestAnimationFrame(fit);
    };
    const size = new ResizeObserver(later);
    size.observe(line);
    const content = new MutationObserver(later);
    content.observe(line, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['aria-current', 'aria-pressed'] });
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

<div class="screen" class:solo={!ligne2} class:tient class:spaced={conseilsEnTete ?? tient} use:pageMark={tient && 'holds'} bind:this={root} style:--ln3-h={headH > LN3 + 1 ? `${headH}px` : null} data-testid="screen" data-screen={id}>
  {#if ligne2}
    <SubMenu ecrans={menu} {courant} cluster={ctx?.cluster ?? ''} alertCount={ctx?.alertCount} pending={ctx?.pending} volets={avecOnglets ? undefined : volets} />
  {/if}
  <div class="entete" class:solo={!ligne2} class:objet={avecOnglets} bind:offsetHeight={headH} bind:this={entete} data-n="0">
    {#if objet}
      <!-- The name stands once, after the way back up: the last level of the trail is the object itself. -->
      {#if dernier && (gardeDernier || fil!.length > 1)}
        <div class="fil">
          <Crumbs trail={fil!.slice(-2, -1)} current={gardeDernier ? dernier.label : undefined} currentType={gardeDernier ? dernier.type : undefined} compact bare={!!dernier.partie || fil!.at(-2)?.label === dernier.label} />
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
    {#each criteres as c (c.params[0])}<Critere critere={c} />{/each}
    {#if explication}<Expliquer texte={aide} etapes={etapesAide} />{:else if aide}<Info text={aide} />{/if}
    {#if avecOnglets && volets}<div class="onglets" data-testid="object-tabs">{@render volets()}</div>{/if}
    <!-- One pill: the state of the screen; without one, the operation in progress, else the versions. -->
    {#if etat && (etat.court || etat.texte)}
      <StatePill niveau={etat.niveau} texte={etat.court ?? etat.texte} bulle={etat.bulle} />
    {:else if pilled}
      <StatePill niveau="warn" texte={pilled.pill.titre} testid={pilled.pill.testid} />
    {/if}
    <span class="spacer"></span>
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>
  <div class="corps">
    <div class="contenu">{@render children?.()}</div>
    <SidePanel etat={lateral} apercu={apercu.rappel ? rappel : undefined} {droite} detailSansTitre={droiteSansTitre} {pied} conseilsEnTete={conseilsEnTete ?? tient} {liens} {voies} />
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
  /* The name is on the middle of its icon, as the panes beside it are on the middle of the line. */
  .entete.objet :global(h1 > svg:first-child) {
    vertical-align: -0.66em;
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
  /* A button of the bar keeps its word at every width (the camera of a photo is alone elsewhere, under 1300 px). */
  .entete.objet .actions :global(.photo .lab) {
    display: inline;
  }
  /* The rule of the fold, measured by the script above. */
  :global(.entete.objet[data-n='1']) {
    /* 24 characters and the drawing of the name: a name of that length is never cut, the actions pass under it (step 6). */
    --nom-max: calc(24ch + 2.5rem);
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'])) {
    --nom-max: calc(24ch + 2.5rem);
    gap: var(--s2);
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'])) .onglets :global(a) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  :global(.entete.objet:is([data-n='2'], [data-n='3'], [data-n='4'], [data-n='5'])) .onglets :global(.n) {
    display: none;
  }
  /* Step 3: a button that does not fit loses its drawing, never its word (the main one last, at step 5). A button that is its drawing alone keeps it. */
  :global(.entete.objet:is([data-n='3'], [data-n='4'])) .actions :global(.act:not(.primary, .compact) > :is(svg, .picto)),
  :global(.entete.objet[data-n='5']) .actions :global(.act:not(.compact) > :is(svg, .picto)) {
    display: none;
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
  :global(.entete.objet:is([data-n='4'], [data-n='5'])) .fil :global(.dest) {
    display: none;
  }
  /* The past date: the sentence of the actions is cut down to a clock, its whole text in `title`. */
  /* The button that explains the screen keeps its "?" of 28 px and gives up its word at the step of the drawings of the buttons. */
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) :global([data-testid='aide-bouton'] .mot) {
    display: none;
  }
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'], [data-n='6'])) :global([data-testid='aide-bouton']) {
    padding: 0;
  }
  :global(.entete.objet:is([data-n='3'], [data-n='4'], [data-n='5'])) .actions :global([data-testid='actions-past']) {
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
  /* Between steps 5 and 6: the last squeeze of one row. */
  :global(.entete.objet[data-tight]) .onglets :global(a) {
    padding-inline: var(--s1);
  }
  :global(.entete.objet[data-tight]) .actions :global(.act) {
    padding-inline: var(--s2);
    font-size: var(--t1);
  }
  /* Step 6: two rows, the actions alone on the second one; step 7 wraps too. */
  :global(.entete.objet:is([data-n='6'], [data-n='7'])) {
    flex-wrap: wrap;
    row-gap: var(--s2);
    padding-block: var(--s2);
  }
  :global(.entete.objet:is([data-n='6'], [data-n='7'])) .spacer {
    display: none;
  }
  :global(.entete.objet:is([data-n='6'], [data-n='7'])) .actions {
    flex: 0 0 100%;
    min-width: 0;
    margin: 0;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  :global(.entete.objet:is([data-n='6'], [data-n='7'])) .actions :global(.bar) {
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  :global(.entete.objet[data-n='6']) {
    --nom-max: 40ch;
  }
  /* Step 7: three rows. The name and its state first, then the panes on a line of their own, then the actions. */
  :global(.entete.objet[data-n='7']) > :global(.fil),
  :global(.entete.objet[data-n='7']) > :global(h1) {
    flex: 0 1 auto;
    min-width: 2.6rem;
    max-width: 100%;
  }
  :global(.entete.objet[data-n='7']) .onglets {
    order: 1;
    flex: 0 0 100%;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: thin;
    white-space: nowrap;
  }
  :global(.entete.objet[data-n='7']) .actions {
    order: 2;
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
  @media (max-width: 1100px) {
    .corps {
      flex-direction: column;
      align-items: stretch;
    }
  }
  /* Between 801 and 1100 px SidePanel does not say it yet: the column takes the flow here (the open assistant stays laid over the page). */
  @media (min-width: 801px) and (max-width: 1100px) {
    .corps > :global(.droite:not(.assisting)) {
      position: static;
      width: auto;
      height: auto;
      border-left: none;
      border-top: 1px solid var(--border);
    }
    .corps > :global(.droite) :global(.vert) {
      writing-mode: horizontal-tb;
    }
  }
  .contenu {
    flex: 1;
    min-width: 0;
    /* The page brings its own side margins (main): a second one here would take 32 px of width from every screen. */
    padding: var(--s3) 0 0;
  }
  /* Beside the column of the right the content keeps a margin of its own: the last tile of a strip did touch the border of the column. */
  @media (min-width: 1101px) {
    .contenu {
      padding-right: var(--s3);
    }
  }
  /* The parts of a screen of v0.59 (its figures, its choices, its card) stand apart the same way at every width, whether it holds in the window or scrolls. */
  .screen.spaced .contenu {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .screen.spaced .contenu > :global(*) {
    min-width: 0;
  }
  /* A page starts at the top of the content: no margin of its own over its first element, no gap for the place of a note that nobody writes. */
  .contenu > :global(:first-child) {
    margin-top: 0;
  }
  .contenu > :global(:is(.note-host, [data-testid='note-host']):empty) {
    display: none;
  }
  /* A screen that holds in the window (`tient`): from the body down to the last card, each box takes the height that is left, so the banners
     above line 1 take theirs without pushing the screen out. Narrower than 1100 px or lower than 700 px, it is a page that scrolls again;
     so is it while the panel of a gesture is open, which would otherwise crush the drawing under it. */
  @media (min-width: 1101px) and (min-height: 700px) {
    :global(:root[data-page-holds]:not([data-page-gesture]) body) {
      display: flex;
      flex-direction: column;
      box-sizing: border-box;
      height: 100dvh;
    }
    :global(:root[data-page-holds]:not([data-page-gesture]) :is(#app, .workspace, main)) {
      display: flex;
      flex: 1;
      min-height: 0;
    }
    :global(:root[data-page-holds]:not([data-page-gesture]) :is(#app, main)) {
      flex-direction: column;
    }
    :global(:root[data-page-holds]:not([data-page-gesture]) .workspace) {
      align-items: stretch;
    }
    :global(:root[data-page-holds]:not([data-page-gesture]) main) {
      padding-bottom: 0;
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient,
    :global(:where(:root):not([data-page-gesture])) .screen.tient .corps {
      flex: 1;
      min-height: 0;
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient .corps {
      align-items: stretch;
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient .corps > :global(.droite) {
      height: auto;
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient .contenu {
      display: flex;
      flex-direction: column;
      gap: var(--s2);
      min-height: 0;
      padding-bottom: var(--s3);
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient .contenu > :global(*) {
      flex: none;
    }
    :global(:where(:root):not([data-page-gesture])) .screen.tient .contenu > :global(:last-child:not(.banner)) {
      flex: 1;
      min-height: 0;
    }
    /* The page scrolls: the drawing keeps a height one can read (`DrawBox` takes the greater of this and its own least one). */
    :global(:where(:root)[data-page-gesture]) .screen.tient {
      --draw-min: 420px;
    }
  }
</style>
