// The explanation that is open on the screen: its steps, the one in view, and who asked. The voile and the bubble read it
// (components/aide/Explication.svelte); the button, the tour and the assistant open it.
import type { Etape } from './registre';

export type Source = 'bouton' | 'visite' | 'assistant';

export interface Ouverture {
  source: Source;
  /** What had the focus: it gets it back when the explanation closes. */
  depuis?: HTMLElement | null;
  /** Called when the last step is done (Terminer), not when it is closed. */
  onfin?: () => void;
}

class Lecteur {
  etapes = $state.raw<Etape[]>([]);
  /** The step in view; -1: closed. */
  i = $state(-1);
  source = $state<Source>('bouton');
  /** The steps whose zone the screen does not draw (a magnifier with nothing to enlarge): neither walked nor counted. Kept by the reader for what the button opens. */
  manque = $state.raw<boolean[]>([]);
  /** Counts the openings: the same steps opened again start over (the effects of the reader read it). */
  ouverture = $state(0);
  depuis: HTMLElement | null = null;
  private onfin: (() => void) | undefined;

  ouvert = $derived(this.i >= 0 && this.etapes.length > 0);
  etape = $derived(this.ouvert ? this.etapes[this.i] : undefined);
  /** The step drawn after this one, and before it; -1: none. */
  apres = $derived(this.etapes.findIndex((_, j) => j > this.i && !this.manque[j]));
  avant = $derived(this.etapes.reduce((k, _, j) => (j < this.i && !this.manque[j] ? j : k), -1));

  ouvrir(etapes: Etape[], o: Ouverture) {
    this.etapes = etapes;
    this.manque = [];
    this.source = o.source;
    this.depuis = o.depuis ?? null;
    this.onfin = o.onfin;
    this.i = etapes.length ? 0 : -1;
    this.ouverture++;
  }

  aller(i: number) {
    if (!this.ouvert) return;
    this.i = Math.max(0, Math.min(i, this.etapes.length - 1));
  }

  /** The next step drawn; past the last one it ends (onfin) and closes. */
  suivant() {
    if (!this.ouvert) return;
    if (this.apres < 0) {
      const fin = this.onfin;
      this.fermer();
      fin?.();
    } else this.i = this.apres;
  }

  precedent() {
    if (this.ouvert && this.avant >= 0) this.i = this.avant;
  }

  fermer() {
    this.i = -1;
    this.etapes = [];
    this.manque = [];
    this.onfin = undefined;
  }
}

export const lecteur = new Lecteur();
