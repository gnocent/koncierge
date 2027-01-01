<script lang="ts">
  // The explanation of a screen, on the screen: a veil with a hole on the zone in turn, and a bubble beside it (or, for the assistant,
  // a numbered mark). The state is lib/aide/lecteur; the geometry, lib/aide/pose. Mounted once, in App.svelte.
  import { untrack } from 'svelte';
  import { lecteur } from '../../lib/aide/lecteur.svelte';
  import { contient, inter, poseBulle, reunion, type Rect } from '../../lib/aide/pose';
  import { delaiAttente, dessine, type Etape } from '../../lib/aide/registre';
  import { marks, t } from '../../lib/i18n';
  import { phrases } from '../../lib/aide/phrases';
  import { voix } from '../../lib/aide/voix.svelte';
  import { onEscape, PANEL } from '../../lib/keys';
  import { prefs } from '../../lib/prefs.svelte';
  import { assistant } from '../../lib/assistant.svelte';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';

  const CHOISI = '[aria-pressed="true"]';
  const LARGEUR = 330;
  const MARGE_TROU = 5;
  /** How long the assistant's panel may be missing before the veil goes; a zone that is not drawn is waited for as registre.delaiAttente says. */
  const ATTENTE = 1500;
  /** Below, the column of the assistant is under the page: no number beside the zone, no second hole. Below COUVRE_MAX it covers the right. */
  const LARGE_MIN = 800;
  const COUVRE_MAX = 1100;

  let racine = $state<HTMLElement>();
  let bulle = $state<HTMLElement>();
  let hauteur = $state(0);
  let fenetre = $state({ w: innerWidth, h: innerHeight });
  let zone = $state<Rect | null>(null);
  let panneau = $state<Rect | null>(null);
  let vide = $state(false);
  /** The zone stands out of sight (scrolled away, or under the assistant): `zone` is then a mark at the nearest edge, with no hole in the veil. */
  let hors = $state(false);

  const visible = (el: Element) => el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden';
  const rectDe = (r: DOMRect): Rect => ({ x: r.x, y: r.y, w: r.width, h: r.height });

  /** The part of an element that one sees: cut by the boxes that scroll or clip it, and by the window. */
  function vu(el: Element): Rect | null {
    let r: Rect | null = rectDe(el.getBoundingClientRect());
    for (let p = el.parentElement; p && p !== document.body && p !== document.documentElement && r; p = p.parentElement) {
      const cs = getComputedStyle(p);
      if (cs.overflowX !== 'visible' || cs.overflowY !== 'visible') r = inter(r, rectDe(p.getBoundingClientRect()));
    }
    return r && inter(r, { x: 0, y: 0, w: innerWidth, h: innerHeight });
  }

  /** The elements of a step: those of its anchor that are shown, the one of its object, else all, or one (`premier`). */
  function elements(e: Etape): Element[] {
    let els = [...document.querySelectorAll(`[data-anchor="${CSS.escape(e.ancre)}"]`)].filter(visible);
    if (e.objet) {
      // An element may stand for several objects (the brokers of a machine: 5|6|7); one that no zone names (a dot of a cloud) is lit too.
      let own = els.filter((el) => el.getAttribute('data-objet') === e.objet || el.getAttribute('data-objet')?.split('|').includes(e.objet!));
      if (!own.length) own = [...document.querySelectorAll(`[data-objet="${CSS.escape(e.objet)}"]`)].filter(visible);
      if (own.length) els = own;
    }
    // One among many: the one chosen on the screen, which its column already tells, else the first.
    return e.premier ? [els.find((el) => el.closest(CHOISI) ?? el.querySelector(CHOISI)) ?? els[0]].filter(Boolean) : els;
  }

  /** The block of the assistant when it shows beside the screen (its column under the page, below 800 px, is no block). */
  function blocAssistant(): Rect | null {
    if (lecteur.source !== 'assistant' || innerWidth < LARGE_MIN) return null;
    const a = document.querySelector('[data-testid="side-assistant"]');
    return a && visible(a) ? vu(a) : null;
  }

  /** What the step lights: the union of what one sees of its elements; null when none is drawn. Below 1100 px the assistant covers the right of the screen: what it hides is out of view. */
  function zoneDe(e: Etape): Rect | null {
    const r = reunion(elements(e).map(vu).filter((x): x is Rect => !!x));
    if (!r || innerWidth >= COUVRE_MAX) return r;
    const a = blocAssistant();
    if (!a || r.x + r.w <= a.x) return r;
    return r.x >= a.x ? null : { ...r, w: a.x - r.x };
  }

  // What changes the explanation: a new one (the first zone is waited for longer), a step (direction, waiting, scroll).
  let premiere = true;
  let attend = 0;
  let sens = 1;
  let avant = -1;
  let defile = -1;
  let sansBloc = 0;

  $effect(() => {
    lecteur.etapes;
    lecteur.ouverture;
    untrack(() => {
      premiere = true;
      attend = 0;
      avant = -1;
      defile = -1;
      sansBloc = 0;
      vide = false;
      hors = false;
      if (lecteur.etapes.length) voix.rearmer();
    });
  });

  let ouvertureVue = -1;
  $effect(() => {
    const i = lecteur.i;
    const ouverture = lecteur.ouverture;
    untrack(() => {
      if (i < 0) {
        zone = null;
        return;
      }
      if (avant >= 0 && i !== avant) sens = i > avant ? 1 : -1;
      avant = i;
      attend = 0;
      defile = -1;
      // A step of the same opening keeps the zone of the one before until the new one is measured: the bubble is not made again, the
      // focus stays on Next. A new opening starts clean.
      if (ouverture !== ouvertureVue) zone = null;
      ouvertureVue = ouverture;
      refaire();
    });
  });

  /** A zone is absent only when no element shown (in the CSS sense) carries its anchor: one drawn out of sight is scrolled to. */
  const presente = (e: Etape) => elements(e).length > 0;

  /** Skips the zone that does not come, in the direction of the walk; none shown at all: says so. */
  function sauter() {
    const { etapes, i } = lecteur;
    const cherche = (dir: number) => {
      for (let j = i + dir; j >= 0 && j < etapes.length; j += dir) if (presente(etapes[j])) return j;
      return -1;
    };
    let j = cherche(sens);
    if (j < 0 && sens < 0) j = cherche(1);
    if (j >= 0) return lecteur.aller(j);
    if (etapes.some((e, k) => k !== i && presente(e))) return lecteur.fermer();
    vide = true;
  }

  /** What the button opens stands on a screen that is there: a zone it does not draw is not a step (it is, once it is drawn). */
  function releve() {
    if (lecteur.source !== 'bouton') return;
    const manque = lecteur.etapes.map((e) => !presente(e));
    if (manque.some((m, j) => m !== !!lecteur.manque[j])) lecteur.manque = manque;
  }

  /** Brings an element in view: in the middle, or its top at a third of the window when it is tall, so that the bubble has its room. */
  function amene(el: Element, brut: DOMRect) {
    el.scrollIntoView({ block: 'center', inline: brut.width > innerWidth ? 'start' : 'center', behavior: 'instant' });
    if (brut.height <= innerHeight / 2) return;
    const dy = el.getBoundingClientRect().top - innerHeight / 3;
    for (let p = el.parentElement; p; p = p.parentElement) {
      if (p.scrollHeight > p.clientHeight + 1 && ['auto', 'scroll'].includes(getComputedStyle(p).overflowY)) return void (p.scrollTop += dy);
    }
    scrollBy({ top: dy, behavior: 'instant' });
  }

  function refaire() {
    const e = lecteur.etape;
    if (!e || vide) return;
    releve();
    fenetre = { w: innerWidth, h: innerHeight };
    const els = elements(e);
    // Drawn but out of sight (a drawing that scrolls sideways, a column under the page, a zone under the assistant): scrolled to first, once per step.
    if (els.length && defile !== lecteur.i) {
      defile = lecteur.i;
      const el = els[0];
      const brut = el.getBoundingClientRect();
      const q = vu(el);
      // Enough of it: all of it, or half of what the window can show of one that is larger.
      if (!q || q.h < Math.min(brut.height, innerHeight / 2) - 1 || q.w < Math.min(brut.width, innerWidth / 2) - 1 || !zoneDe(e)) {
        amene(el, brut);
        requestAnimationFrame(refaire);
        return;
      }
    }
    let r = zoneDe(e);
    // Several elements wider than the window: the first one.
    if (r && els.length > 1 && r.w > innerWidth - 16) r = vu(els[0]) ?? r;
    if (!r && els.length) r = vu(els[0]);
    let loin = false;
    if (!r && els.length) {
      // Drawn but out of the window (the person scrolls): the zone is not absent, the mark stands at the edge nearest to it.
      const brut = reunion(els.map((el) => rectDe(el.getBoundingClientRect())));
      if (brut) {
        const a = blocAssistant();
        const bord = a && innerWidth < COUVRE_MAX ? a.x : innerWidth;
        const x = Math.max(0, Math.min(brut.x, bord - 1));
        const y = Math.max(0, Math.min(brut.y, innerHeight - 1));
        r = { x, y, w: Math.max(1, Math.min(brut.w, bord - x)), h: Math.max(1, Math.min(brut.h, innerHeight - y)) };
        loin = true;
      }
    }
    if (!r) {
      zone = null;
      attend ||= Date.now();
      const dessinees = lecteur.etapes.filter(presente).map((x) => x.ancre);
      // One sentence instead of the drawing (nothing collected, nothing to show): told at once, the column alone explains nothing.
      if (lecteur.source === 'bouton' && !dessine(dessinees) && document.querySelector('main [data-vide]')) {
        if (Date.now() - attend > 500) vide = true;
        return;
      }
      if (Date.now() - attend > delaiAttente({ premiere, ancre: e.ancre, visite: lecteur.source === 'visite', dessinees })) sauter();
      return;
    }
    attend = 0;
    premiere = false;
    if (hors !== loin) hors = loin;
    if (!zone || zone.x !== r.x || zone.y !== r.y || zone.w !== r.w || zone.h !== r.h) zone = r;
    if (lecteur.source === 'assistant') {
      const ra = blocAssistant();
      if (ra?.x !== panneau?.x || ra?.y !== panneau?.y || ra?.w !== panneau?.w || ra?.h !== panneau?.h) panneau = ra;
      // The panel that carries the commands of the guide is gone (folded to its rail, closed): no veil without them.
      const bloc = document.querySelector('[data-testid="side-assistant"]');
      if (!assistant.open) lecteur.fermer();
      else if (!(bloc && visible(bloc))) {
        sansBloc ||= Date.now();
        if (Date.now() - sansBloc > ATTENTE) lecteur.fermer();
      } else sansBloc = 0;
    } else panneau = null;
  }

  $effect(() => {
    if (!lecteur.ouvert) return;
    const id = setInterval(refaire, 250);
    addEventListener('resize', refaire);
    addEventListener('scroll', refaire, true);
    return () => {
      clearInterval(id);
      removeEventListener('resize', refaire);
      removeEventListener('scroll', refaire, true);
    };
  });

  // One press of Escape silences the voice when it speaks, else closes the explanation (and nothing else under it).
  $effect(() => {
    if (!lecteur.ouvert) return;
    return onEscape(PANEL, () => {
      if (!lecteur.ouvert) return false;
      if (lisait && voix.etat !== 'repos') voix.taire();
      else lecteur.fermer();
      return true;
    });
  });

  // The focus: the bubble takes it, the one who had it gets it back.
  let etaitOuvert = false;
  $effect(() => {
    const ouvert = lecteur.ouvert;
    untrack(() => {
      if (etaitOuvert && !ouvert) {
        const d = lecteur.depuis;
        if (d?.isConnected) d.focus();
      }
      etaitOuvert = ouvert;
    });
  });
  $effect(() => {
    // The assistant's veil leaves the focus where it is: the field that had it gets it back when the veil goes.
    if (lecteur.ouvert && lecteur.source === 'assistant' && !lecteur.depuis) {
      const a = document.activeElement as HTMLElement | null;
      if (a?.closest('[data-testid="side-assistant"]') && a.matches('textarea, input')) lecteur.depuis = a;
    }
    if (bulle && lecteur.source !== 'assistant' && !bulle.contains(document.activeElement)) bulle.focus({ preventScroll: true });
  });

  // Another screen closes what the button or a guide of the assistant opened (a link, Back, another cluster); the tour walks from one screen to another.
  const cle = () => [router.path, ...['tab', 'view', 'pane', 'block', 'mode', 'subject'].map((k) => router.query.get(k) ?? '')].join('|');
  let cleVue = '';
  let cheminVisite = '';
  $effect(() => {
    lecteur.etapes;
    untrack(() => {
      cleVue = cle();
      cheminVisite = router.path;
    });
  });
  // The panel of the assistant folds or closes during a guide: the veil goes with it.
  $effect(() => {
    if (lecteur.ouvert && lecteur.source === 'assistant' && !assistant.open) untrack(() => lecteur.fermer());
  });
  $effect(() => {
    const k = cle();
    untrack(() => {
      if (lecteur.ouvert && (lecteur.source === 'visite' ? router.path !== cheminVisite : k !== cleVue)) lecteur.fermer();
      cleVue = k;
    });
  });

  /** A step done by clicking (the tour): the click is sent to the element of the zone, then one goes on. */
  function avancer(cible?: Element) {
    const e = lecteur.etape;
    // What answers a click, not the ribbon beside it that carries the same anchor.
    const bouton = e && (elements(e).find((el) => el.matches('button, [role="button"]')) ?? elements(e)[0]);
    if (e?.clic) (cible ?? bouton)?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window }));
    lecteur.suivant();
  }

  /** A click on the veil: the smallest zone of the explanation that holds the point is explained; none, it ends. It never reaches the screen.
   * Of two steps on the same zone (the two clicks of the tour), it is the one in view. */
  function clic(ev: MouseEvent) {
    ev.preventDefault();
    ev.stopPropagation();
    let best = -1;
    let aire = Infinity;
    lecteur.etapes.forEach((e, j) => {
      const r = zoneDe(e);
      if (!r || !contient(r, ev.clientX, ev.clientY)) return;
      const a = r.w * r.h;
      if (a < aire || (a === aire && j === lecteur.i)) {
        best = j;
        aire = a;
      }
    });
    // The last zone of the assistant: any click on the veil ends it, and nothing under it is touched. A click outside every zone
    // ends the explanation of the button too; the tour only ends by its cross, Escape or Done.
    if (lecteur.source === 'assistant' && lecteur.apres < 0) return lecteur.fermer();
    if (best < 0) {
      if (lecteur.source !== 'visite') lecteur.fermer();
      return;
    }
    if (best === lecteur.i && lecteur.etape?.clic) {
      const sous = document.elementsFromPoint(ev.clientX, ev.clientY).find((el) => !racine?.contains(el));
      avancer(sous && elements(lecteur.etape).some((el) => el.contains(sous)) ? sous : undefined);
    } else lecteur.aller(best);
  }

  function touche(ev: KeyboardEvent) {
    if (!lecteur.ouvert || ev.defaultPrevented || ev.altKey || ev.ctrlKey || ev.metaKey) return;
    const on = ev.target as HTMLElement;
    if (on?.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(on?.tagName)) return;
    if (ev.key === 'ArrowRight') avancer();
    else if (ev.key === 'ArrowLeft') lecteur.precedent();
    else return;
    ev.preventDefault();
  }

  /** Tab turns inside the bubble and the bar of the voice (Pause, Stop). */
  function tourne(ev: KeyboardEvent) {
    if (ev.key !== 'Tab' || !racine) return;
    // Only what is shown: the bar of the voice is hidden under 800 px.
    const f = [...racine.querySelectorAll<HTMLElement>(':is(.bulle, .voix-barre) :is(button:not([disabled]), [href], [tabindex]:not([tabindex="-1"]))')].filter(visible);
    if (!f.length) return ev.preventDefault();
    const premier = f[0];
    const dernier = f[f.length - 1];
    const on = document.activeElement;
    if (ev.shiftKey && (on === premier || on === bulle)) {
      ev.preventDefault();
      dernier.focus();
    } else if (!ev.shiftKey && on === dernier) {
      ev.preventDefault();
      premier.focus();
    }
  }

  const trous = $derived.by(() => {
    const l: Rect[] = [];
    if (zone && !hors) l.push({ x: zone.x - MARGE_TROU, y: zone.y - MARGE_TROU, w: zone.w + 2 * MARGE_TROU, h: zone.h + 2 * MARGE_TROU });
    if (panneau && !etroit) l.push(panneau);
    return l;
  });
  const pose = $derived(vide || !zone ? null : poseBulle(zone, { w: LARGEUR, h: hauteur || 200 }, fenetre));
  const capte = $derived(
    panneau
      ? `path(evenodd, 'M0 0H${fenetre.w}V${fenetre.h}H0ZM${panneau.x} ${panneau.y}h${panneau.w}v${panneau.h}h${-panneau.w}Z')`
      : undefined,
  );
  /** The question of the button: only when the assistant has its panel (the tour does not offer it). */
  const demandable = $derived(lecteur.source === 'bouton' && session.info?.assistant?.panel === true);
  function demander() {
    const titre = lecteur.etape?.titre;
    if (!titre || assistant.busy) return;
    lecteur.fermer();
    assistant.toggle(true);
    assistant.send(t('aide.question', { titre }));
  }
  const fin = $derived(lecteur.apres < 0);
  /** The assistant under the page: its zones are told in the ordinary bubble. */
  const etroit = $derived(fenetre.w < LARGE_MIN);

  // The voice: a step is read once its zone is lit; at the end of it, the next one comes after a breath (the last one, and a step
  // that waits for a click, wait). A step, a stop, a close or a silence cuts the reading; the assistant reads its own answers.
  const PAUSE_ENTRE = 700;
  const FIN_ASSISTANT = 1200;
  /** The bubble is the one that reads (the assistant may have taken the voice). */
  const lisait = $derived(voix.qui === 'bulle');
  let minuteur: ReturnType<typeof setTimeout> | undefined;
  const montre = $derived(!vide && !!zone);
  $effect(() => {
    void lecteur.i;
    void lecteur.etapes;
    void lecteur.ouverture;
    const peut = montre;
    const actif = voix.active;
    untrack(() => {
      clearTimeout(minuteur);
      const e = lecteur.etape;
      // `lire` cuts the reading before it, and keeps what is being prepared for this step.
      if (!lecteur.ouvert || !e || !peut || !actif) return void (voix.qui === 'bulle' && voix.arreter());
      const i0 = lecteur.i;
      voix.lire(phrases(e), {
        qui: 'bulle',
        souffle: lecteur.apres >= 0 && !e.clic ? PAUSE_ENTRE : 0,
        ensuite: () => {
          const n = lecteur.apres;
          return n >= 0 && lecteur.i === i0 ? phrases(lecteur.etapes[n]) : undefined;
        },
        fin: () => {
          if (lecteur.i !== i0 || !lecteur.ouvert) return;
          // The last zone of the assistant, read to its end: the veil goes by itself, the panel keeps the answer.
          if (lecteur.apres < 0) {
            if (lecteur.source === 'assistant') minuteur = setTimeout(() => lecteur.i === i0 && lecteur.ouvert && lecteur.fermer(), FIN_ASSISTANT);
            return;
          }
          if (!e.clic && voix.active) lecteur.suivant();
        },
      });
    });
  });
  /** The speaker: the same setting as the box of the menu. */
  function parler() {
    if (voix.active) {
      prefs.setVoix(false);
      voix.arreter();
    } else {
      prefs.setVoix(true);
      voix.rearmer();
    }
  }
  /** The index, in what is read, of the line shown (the title is the first sentence; an explanation by one sentence has no line). */
  // A step of the tour may have one line only: the voice counts the lines that are there.
  type Ligne = 'titre' | 'quoi' | 'regarder' | 'ensuite';
  const lignes = $derived((['titre', 'quoi', 'regarder', 'ensuite'] as Ligne[]).filter((k) => e?.[k]));
  const lue = (k: Ligne) => !e?.phrase && lisait && voix.etat !== 'repos' && lignes[voix.ligne] === k;
  /** The numbers shown: two steps of the tour stand under one, and a zone that is not drawn has none. */
  const compte = (j: number) => j === lecteur.i || !lecteur.manque[j];
  const rangDe = (j: number) => lecteur.etapes[j]?.rang ?? lecteur.etapes.filter((_, k) => k <= j && compte(k)).length;
  const rangs = $derived([...new Set(lecteur.etapes.flatMap((_, j) => (compte(j) ? [rangDe(j)] : [])))]);
  const e = $derived(lecteur.etape);
</script>

<svelte:window onkeydown={touche} />

{#if lecteur.ouvert && e}
  <div class="aide" bind:this={racine}>
    {#if zone || vide}
      <svg class="voile" data-testid="aide-voile" width={fenetre.w} height={fenetre.h} aria-hidden="true">
        <defs>
          <mask id="aide-trous" maskUnits="userSpaceOnUse" x="0" y="0" width={fenetre.w} height={fenetre.h}>
            <rect x="0" y="0" width={fenetre.w} height={fenetre.h} fill="white" />
            {#each trous as r (`${r.x}|${r.y}`)}<rect x={r.x} y={r.y} width={r.w} height={r.h} rx="8" fill="black" />{/each}
          </mask>
        </defs>
        <rect class="noir" x="0" y="0" width={fenetre.w} height={fenetre.h} mask="url(#aide-trous)" />
        {#if zone && !hors}<rect class="cadre" x={zone.x - MARGE_TROU} y={zone.y - MARGE_TROU} width={zone.w + 2 * MARGE_TROU} height={zone.h + 2 * MARGE_TROU} rx="8" />{/if}
      </svg>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="capte" style:clip-path={capte} onclick={clic}></div>
    {/if}
    {#if vide}
      <div class="bulle centree" role="dialog" aria-modal="true" aria-label={t('aide.bouton.bulle')} tabindex="-1" bind:this={bulle} onkeydown={tourne} data-testid="aide-bulle">
        <p data-testid="aide-vide">{t('aide.vide')}</p>
        <button type="button" class="ferme" onclick={() => lecteur.fermer()} title={t('aide.fermer')} aria-label={t('aide.fermer')} data-testid="aide-fermer">×</button>
      </div>
    {:else if zone && lecteur.source === 'assistant' && !etroit}
      <span class="numero" style:left="{Math.max(4, Math.min(zone.x - MARGE_TROU - 10, (panneau ? panneau.x : fenetre.w) - 28))}px" style:top="{Math.max(4, zone.y - MARGE_TROU - 10)}px" data-testid="aide-numero">{e.rang ?? lecteur.i + 1}</span>
    {:else if zone && pose}
      <div
        class="bulle"
        role="dialog"
        aria-modal="true"
        aria-labelledby="aide-titre"
        tabindex="-1"
        bind:this={bulle}
        bind:clientHeight={hauteur}
        onkeydown={tourne}
        style:left="{pose.x}px"
        style:top="{pose.y}px"
        style:width="{pose.w}px"
        data-testid="aide-bulle"
        data-ancre={e.ancre}
      >
        <header>
          <h2 id="aide-titre" data-testid="aide-titre" class:lue={lue('titre')}>{marks(e.titre)}</h2>
          <span class="rang">{t('aide.rang', { i: rangDe(lecteur.i), n: rangs.length })}</span>
          {#if voix.disponible}
            <button type="button" class="voix" class:parle={lisait && voix.etat === 'lecture'} aria-pressed={voix.active} onclick={parler} title={t(voix.active ? 'aide.voix.arreter' : 'aide.voix.lire')} aria-label={t(voix.active ? 'aide.voix.arreter' : 'aide.voix.lire')} data-testid="aide-voix">
              <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2 6h2.5L8 3v10L4.5 10H2Z" class="hp" /><path d="M10.5 5.5a3.6 3.6 0 0 1 0 5" class="onde o1" /><path d="M12.4 3.6a6.2 6.2 0 0 1 0 8.8" class="onde o2" /></svg>
            </button>
          {/if}
          <button type="button" class="ferme" onclick={() => lecteur.fermer()} title={t('aide.fermer')} aria-label={t('aide.fermer')} data-testid="aide-fermer">×</button>
        </header>
        <ul>
          {#if e.phrase}
            <li>
              <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="4" class="point" /></svg>
              <span>{marks(e.phrase)}</span>
            </li>
          {:else}
          {#if e.quoi}
          <li class:lue={lue('quoi')}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="4" class="point" /></svg>
            <span>{marks(e.quoi)}</span>
          </li>
          {/if}
          {#if e.regarder}
          <li class:lue={lue('regarder')}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M1 8c2-3.5 4.3-5 7-5s5 1.5 7 5c-2 3.5-4.3 5-7 5S3 11.5 1 8Z" class="oeil" /><circle cx="8" cy="8" r="2.2" class="pupille" /></svg>
            <span><span class="sr">{t('aide.regarder')} </span>{marks(e.regarder)}</span>
          </li>
          {/if}
          {#if e.ensuite}
            <li class:lue={lue('ensuite')}>
              <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2 8h10M8 3.5 12.5 8 8 12.5" class="fleche" /></svg>
              <span><span class="sr">{t('aide.ensuite')} </span>{marks(e.ensuite)}</span>
            </li>
          {/if}
          {/if}
        </ul>
        {#if demandable}
          <button type="button" class="demander" disabled={assistant.busy} onclick={demander} data-testid="aide-demander">{t('aide.demander')}</button>
        {/if}
        <footer>
          <button type="button" class="nav" disabled={lecteur.avant < 0} onclick={() => lecteur.precedent()} data-testid="aide-precedent">{t('aide.precedent')}</button>
          <span class="points">
            {#each rangs as r (r)}
              <button type="button" class="p" class:ici={r === rangDe(lecteur.i)} aria-label={t('aide.rang', { i: r, n: rangs.length })} aria-current={r === rangDe(lecteur.i) ? 'step' : undefined} onclick={() => lecteur.aller(lecteur.etapes.findIndex((_, j) => compte(j) && rangDe(j) === r))}></button>
            {/each}
          </span>
          <button type="button" class="nav primaire" onclick={() => avancer()} data-testid="aide-suivant">{fin ? t('aide.terminer') : t('aide.suivant')}</button>
        </footer>
      </div>
    {/if}
    {#if lisait && voix.etat !== 'repos'}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div class="voix-barre" role="group" aria-label={t('aide.voix')} onkeydown={tourne} data-testid="voix-barre">
        <span class="etat" role="status">{t(voix.etat === 'pause' ? 'aide.voix.enPause' : voix.attend ? 'aide.voix.attend' : 'aide.voix.lecture')}</span>
        <button type="button" onclick={() => (voix.etat === 'pause' ? voix.reprendre() : voix.pause())} data-testid="voix-pause">{t(voix.etat === 'pause' ? 'aide.voix.reprendre' : 'aide.voix.pause')}</button>
        <button type="button" onclick={() => voix.taire()} data-testid="voix-arreter">{t('aide.voix.stop')}</button>
      </div>
    {/if}
  </div>
{/if}

<style>
  .voile {
    position: fixed;
    inset: 0;
    z-index: 900;
    pointer-events: none;
  }
  .noir {
    fill: rgb(10 14 26 / 56%);
  }
  :global(:root[data-theme='dark']) .noir {
    fill: rgb(0 0 0 / 62%);
  }
  .cadre {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  /* The veil lets nothing through: the click is the explanation's (clip-path leaves the assistant to the screen). */
  .capte {
    position: fixed;
    inset: 0;
    z-index: 900;
    background: transparent;
  }
  .bulle {
    position: fixed;
    z-index: 910;
    box-sizing: border-box;
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 16px);
    overflow: auto;
    padding: var(--s3) var(--s4);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
    font-size: var(--t2);
    outline: none;
  }
  .bulle:focus-visible {
    box-shadow: var(--shadow-3), 0 0 0 2px var(--accent);
  }
  .centree {
    left: 50%;
    top: 50%;
    width: 330px;
    transform: translate(-50%, -50%);
  }
  header {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
  }
  h2 {
    flex: 1;
    margin: 0;
    font-size: var(--t3);
    font-weight: 600;
  }
  .rang {
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .ferme {
    border: 0;
    background: transparent;
    color: var(--muted);
    font-size: var(--t4);
    line-height: 1;
    cursor: pointer;
    padding: 0 var(--s1);
  }
  .ferme:hover {
    color: var(--text);
  }
  .centree .ferme {
    position: absolute;
    top: var(--s2);
    right: var(--s2);
  }
  ul {
    list-style: none;
    margin: var(--s2) 0 var(--s3);
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  li {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    line-height: 1.4;
  }
  li svg {
    flex: none;
    width: 16px;
    height: 16px;
    margin-top: 0;
  }
  .point {
    fill: var(--accent);
  }
  .oeil {
    fill: color-mix(in srgb, var(--ok) 18%, var(--surface));
    stroke: var(--ok);
    stroke-width: 1.2;
    stroke-linejoin: round;
  }
  .pupille {
    fill: var(--ok);
  }
  .fleche {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  /* The line being read. */
  li.lue,
  h2.lue {
    background: color-mix(in srgb, var(--accent) 14%, transparent);
    border-radius: var(--r1);
    box-shadow: 0 0 0 var(--s1) color-mix(in srgb, var(--accent) 14%, transparent);
  }
  .voix {
    border: 0;
    background: transparent;
    color: var(--muted);
    padding: 0 var(--s1);
    cursor: pointer;
    line-height: 1;
  }
  .voix:hover,
  .voix[aria-pressed='true'] {
    color: var(--accent);
  }
  .voix svg {
    width: 16px;
    height: 16px;
    vertical-align: middle;
  }
  .hp {
    fill: currentColor;
  }
  .onde {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.4;
    stroke-linecap: round;
    opacity: 0.35;
  }
  .voix[aria-pressed='true'] .onde {
    opacity: 1;
  }
  .parle .onde {
    animation: onde 1s ease-in-out infinite;
  }
  .parle .o2 {
    animation-delay: 0.25s;
  }
  @keyframes onde {
    50% {
      opacity: 0.2;
    }
  }
  .voix-barre {
    position: fixed;
    z-index: 920;
    left: 50%;
    bottom: var(--s4);
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
    font-size: var(--t2);
  }
  .voix-barre button {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
  .etat {
    color: var(--muted);
  }
  @media (max-width: 799px) {
    .voix-barre {
      display: none;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .parle .onde {
      animation: none;
    }
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }
  .points {
    display: flex;
    gap: var(--s1);
  }
  .p {
    width: 8px;
    height: 8px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: var(--border-strong, var(--border));
    cursor: pointer;
  }
  .p.ici {
    background: var(--accent);
  }
  .nav {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
  .nav:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .primaire {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  .demander {
    display: block;
    margin: 0 0 var(--s3);
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--accent);
    font-size: var(--t2);
    cursor: pointer;
  }
  .demander:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .numero {
    position: fixed;
    z-index: 910;
    display: grid;
    place-items: center;
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background: var(--accent);
    color: #fff;
    font-size: var(--t1);
    font-weight: 600;
    pointer-events: none;
  }
</style>
