<script lang="ts">
  // The guided tour: the card that offers it (once), and what keeps the screen where each step says it is (a topic chosen, then alone).
  // The click of a step reaches the drawing by the explanation (Explication.svelte) when the veil is clicked; here the address is made
  // to hold what the step shows, whichever way one came (Next, the dots, Previous).
  import { untrack } from 'svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { lecteur } from '../../lib/aide/lecteur.svelte';
  import { pasVisite, visite } from '../../lib/aide/visite.svelte';
  import { clesAjoutees, CLES_VISITE, type Genre } from '../../lib/aide/visiteEtapes';
  import { t } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';

  const CHOIX = /^(topic|family):/;
  const TOPIC = '[data-testid="flow-path-topic"]';
  const ZOOM = CLES_VISITE.filter((k) => k !== 'lu');
  const nulls = (keys: readonly string[]) => Object.fromEntries(keys.map((k) => [k, null]));

  // The offer: once signed in, a cluster has been read, nothing says "seen", and no dialog is open.
  $effect(() => {
    const offrable = session.loaded && !session.needsLogin && clusters.loaded && !visite.dejaVu && visite.possible;
    if (!offrable) return;
    const id = setTimeout(() => {
      if (document.querySelector('[role="dialog"][aria-modal="true"], dialog[open]') || lecteur.ouvert) return;
      if (!visite.dejaVu) visite.vue = 'carte';
    }, 1500);
    return () => clearTimeout(id);
  });

  const actif = $derived(lecteur.ouvert && lecteur.source === 'visite' && lecteur.etapes.length === pasVisite.length);
  let etaitActif = false;
  /** The Flow the tour walks, and what its address held at the start: the end takes off only what the tour added, and only there. */
  let chemin = '';
  let depart: string[] = [];

  const query = () => router.query;
  const choisi = () => CHOIX.test(query().get('lu') ?? '');
  const reduit = () => ZOOM.some((k) => query().has(k));
  const visible = (el: Element) => el.getClientRects().length > 0;
  const topics = () => [...document.querySelectorAll(TOPIC)].filter(visible);

  /** A big cluster is drawn by family: the head of the column says so (the same words as the drawing). */
  const parFamille = () => [...document.querySelectorAll('svg text.m')].some((el) => el.textContent?.trim() === t('flowp.head.topicsByFamily'));

  /** What the tour clicks: the first drawn topic (or family), named on the steps that aim at it as soon as it is drawn. */
  let nom = '';
  let genre: Genre = 'topic';
  function nommer() {
    if (nom) return;
    const first = topics()[0];
    nom = first?.getAttribute('data-objet') ?? '';
    if (!nom) return;
    genre = parFamille() ? 'family' : 'topic';
    pasVisite.forEach((p, i) => {
      const e = lecteur.etapes[i];
      if (p.ancre !== 'ecrit' || !e) return;
      // In place: the explanation reads it at each turn, and a new array would restart it.
      e.objet = nom;
      delete e.premier;
      if (genre === 'family' && p[prefs.lang].ensuiteFamille) e.ensuite = p[prefs.lang].ensuiteFamille;
    });
  }
  const cible = () => topics().find((el) => el.getAttribute('data-objet') === nom);
  const clic = () => cible()?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window }));
  const attendre = async (ok: () => boolean) => {
    for (let k = 0; k < 30 && !ok(); k++) await new Promise((r) => setTimeout(r, 100));
    return ok();
  };

  let tour = 0;
  /** Puts the address in the state of the step in view. */
  async function accorder(i: number) {
    const moi = ++tour;
    const etat = pasVisite[i]?.etat;
    if (etat === 'libre') {
      if (choisi() || reduit()) router.set(nulls(CLES_VISITE));
      return;
    }
    nommer();
    if (!nom || !(await attendre(() => !!cible()))) return;
    if (moi !== tour) return;
    if (etat === 'choisi') {
      if (reduit()) router.set({ ...nulls(ZOOM), lu: `${genre}:${nom}` });
      else if (!choisi()) clic();
    } else if (!reduit()) {
      if (!choisi()) {
        clic();
        if (!(await attendre(choisi)) || moi !== tour) return;
      }
      clic();
    }
  }

  $effect(() => {
    const i = lecteur.i;
    if (!actif) return;
    untrack(() => void accorder(i));
  });

  // The tour ends (done, Escape, the cross): what it chose or reduced goes off the address.
  $effect(() => {
    const on = actif;
    untrack(() => {
      if (!etaitActif && on) {
        chemin = router.path;
        depart = CLES_VISITE.filter((k) => query().has(k));
      }
      if (etaitActif && !on) {
        tour++;
        nom = '';
        genre = 'topic';
        const ajoutees = clesAjoutees(depart, CLES_VISITE.filter((k) => query().has(k)));
        if (router.path === chemin && ajoutees.length) router.set(nulls(ajoutees));
      }
      etaitActif = on;
    });
  });

  // The topic is named as soon as it is drawn, from the first step: the steps that click it aim at it.
  $effect(() => {
    if (!actif) return;
    const id = setInterval(nommer, 250);
    return () => clearInterval(id);
  });
</script>

{#if visite.vue === 'carte'}
  <div class="carte" role="region" aria-label={t('aide.visite.titre')} data-testid="visite-carte">
    <h2>{t('aide.visite.titre')}</h2>
    <p>{t('aide.visite.duree')}</p>
    <div class="actions">
      <button type="button" class="primaire" onclick={() => visite.commencer()} data-testid="visite-commencer">{t('aide.visite.commencer')}</button>
      <button type="button" onclick={() => visite.plusTard()} data-testid="visite-plus-tard">{t('aide.visite.tard')}</button>
    </div>
  </div>
{:else if visite.vue === 'dit'}
  <section class="carte dit" role="status" data-testid="visite-carte">
    <p>{t('aide.visite.tard.dit')}</p>
  </section>
{:else if visite.vue === 'vide'}
  <section class="carte dit" role="status" data-testid="visite-vide">
    <p>{t('aide.vide')}</p>
  </section>
{/if}

<style>
  .carte {
    position: fixed;
    right: var(--s4);
    bottom: var(--s4);
    z-index: 25; /* over the page and its foot, under the header (26): the menu of the account opens over it */
    box-sizing: border-box;
    width: 300px;
    padding: var(--s3) var(--s4);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
    font-weight: 600;
  }
  p {
    margin: 0;
    font-size: var(--t2);
  }
  .actions {
    display: flex;
    gap: var(--s2);
    margin-top: var(--s3);
  }
  button {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
  .primaire {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  @media (max-width: 800px) {
    .carte {
      left: var(--s2);
      right: var(--s2);
      bottom: var(--s2);
      width: auto;
    }
  }
</style>
