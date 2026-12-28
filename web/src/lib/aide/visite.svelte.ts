// The guided tour: offered once (a card), started from the card or from the menu of the account. It walks the end to end drawing of the
// Flow and does what it says (a click, a second click); the card and the driver are components/aide/CarteVisite.svelte.
import { lecteur } from './lecteur.svelte';
import { prefs } from '../prefs.svelte';
import { clusters } from '../clusters.svelte';
import { enc, router } from '../router.svelte';
import { session } from '../session.svelte';
import pas from './visite/pas.json';
import { etapesVisite, type Pas } from './visiteEtapes';

const CLE = 'koncierge.tour';

function lu(): boolean {
  try {
    return localStorage.getItem(CLE) === 'seen';
  } catch {
    return false;
  }
}

class Visite {
  /** What the card shows: the offer, the sentence that says where the tour stays, the sentence that says nothing is measured, or nothing. */
  vue = $state<'carte' | 'dit' | 'vide' | null>(null);
  /** This browser has been offered the tour (the account says it too, session.tourSeen). */
  vu = $state(lu());

  constructor() {
    // The card offered to an account is not that of the next one.
    session.onEnd(() => (this.vue = null));
  }

  /** The tour was offered, here or on the account. */
  dejaVu = $derived(this.vu || session.tourSeen);

  /** « Déjà vu », here and on the account. */
  marquer() {
    this.vu = true;
    try {
      localStorage.setItem(CLE, 'seen');
    } catch {
      /* the account keeps it */
    }
    session.markTourSeen();
  }

  /** The cluster the tour walks: the one on screen, else the first that has been read; none when no cluster has measures. */
  cluster(): string | undefined {
    const onScreen = router.route.params.cluster;
    if (onScreen && clusters.byId(onScreen)?.read_at) return onScreen;
    return clusters.list.find((c) => c.read_at)?.id;
  }

  /** Is there something to walk. */
  get possible() {
    return this.cluster() !== undefined;
  }

  /** The tour is walking: the veil is open on its steps. */
  get enCours() {
    return lecteur.ouvert && lecteur.source === 'visite';
  }

  async commencer() {
    this.vue = null;
    const id = this.cluster();
    if (id === undefined) {
      // Nothing measured: said at once, by the card (the veil would wait for a zone that no screen has). The tour was not seen: it is
      // still offered, once a cluster is read.
      this.dire('vide', 6000);
      return;
    }
    this.marquer();
    // The address the tour walks is waited for: the tour reads and cleans the address, never the one it left.
    const to = `/c/${enc(id)}/flow?view=path`;
    await router.go(to, location.pathname + location.search === to);
    lecteur.ouvrir(etapesVisite(pas as Pas[], prefs.lang), { source: 'visite' });
  }

  private dire(vue: 'dit' | 'vide', ms: number) {
    this.vue = vue;
    setTimeout(() => {
      if (this.vue === vue) this.vue = null;
    }, ms);
  }

  plusTard() {
    this.marquer();
    this.dire('dit', 5000);
  }
}

export const visite = new Visite();
export const pasVisite = pas as Pas[];
