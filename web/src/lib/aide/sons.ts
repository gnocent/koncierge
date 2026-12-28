// The sounds of the voice of the server, kept for the page: by text and language, 60 at most (the oldest leaves), one asked at a time (the first sound leaves alone).
// A sound that failed or was given up is not kept. Pure (no Svelte): the loader is given.

export type Charge<T> = (texte: string, lang: string, signal: AbortSignal) => Promise<T>;

const abandon = () => new DOMException('aborted', 'AbortError');

export class Sons<T> {
  private faits = new Map<string, T>();
  private enCours = new Map<string, { p: Promise<T>; ctl: AbortController }>();
  private file: { go: () => void; ko: (e: unknown) => void }[] = [];
  private actifs = 0;

  private charge: Charge<T>;
  private max: number;
  private simultanes: number;
  /** The wait before the one new try of a sound that failed. */
  private reessai: number;

  constructor(charge: Charge<T>, max = 60, simultanes = 1, reessai = 400) {
    this.charge = charge;
    this.max = max;
    this.simultanes = simultanes;
    this.reessai = reessai;
  }

  private cle = (texte: string, lang: string) => `${lang}|${texte}`;

  /** The sound, from the memory, from the call already made, or asked now: before all that waits when it is the one to play. */
  obtenir(texte: string, lang: string, presse = false): Promise<T> {
    const k = this.cle(texte, lang);
    if (this.faits.has(k)) return Promise.resolve(this.faits.get(k) as T);
    const deja = this.enCours.get(k);
    if (deja) return deja.p;
    const ctl = new AbortController();
    const p: Promise<T> = this.essayer(texte, lang, ctl.signal, presse)
      .then((v) => {
        this.faits.set(k, v);
        while (this.faits.size > this.max) this.faits.delete(this.faits.keys().next().value as string);
        return v;
      })
      .finally(() => {
        if (this.enCours.get(k)?.p === p) this.enCours.delete(k);
      });
    this.enCours.set(k, { p, ctl });
    return p;
  }

  /** Asked once more after a pause when it fails; a give-up is not tried again. */
  private async essayer(texte: string, lang: string, signal: AbortSignal, presse: boolean): Promise<T> {
    await this.creneau(signal, presse);
    try {
      try {
        if (signal.aborted) throw abandon();
        return await this.charge(texte, lang, signal);
      } catch (e) {
        if (signal.aborted || (e as { name?: unknown })?.name === 'AbortError') throw e;
        await new Promise<void>((ok, ko) => {
          const id = setTimeout(ok, this.reessai);
          signal.addEventListener('abort', () => (clearTimeout(id), ko(abandon())), { once: true });
        });
        return await this.charge(texte, lang, signal);
      }
    } finally {
      this.actifs--;
      this.file.shift()?.go();
    }
  }

  private creneau(signal: AbortSignal, presse: boolean): Promise<void> {
    if (signal.aborted) return Promise.reject(abandon());
    if (this.actifs < this.simultanes) {
      this.actifs++;
      return Promise.resolve();
    }
    return new Promise<void>((ok, ko) => {
      const w = {
        go: () => {
          this.actifs++;
          ok();
        },
        ko,
      };
      if (presse) this.file.unshift(w);
      else this.file.push(w);
      signal.addEventListener(
        'abort',
        () => {
          const j = this.file.indexOf(w);
          if (j >= 0) this.file.splice(j, 1);
          ko(abandon());
        },
        { once: true },
      );
    });
  }

  /** Gives up what has not arrived, but the texts that the next reading begins with; what arrived stays. */
  couper(sauf: string[] = [], lang = '') {
    const garder = new Set(sauf.map((x) => this.cle(x, lang)));
    for (const [k, { ctl }] of [...this.enCours]) {
      if (garder.has(k)) continue;
      this.enCours.delete(k);
      ctl.abort();
    }
  }

  get taille() {
    return this.faits.size;
  }
}
