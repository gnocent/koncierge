// The voice: reads the sentences of an explanation or of an answer, one at a time. The voice of the server when it has one (the
// administrator chose it; one call a sentence, the next asked while the one before is heard), else an installed voice of the browser
// only (a voice online would send the text over the Internet). The explanation and the assistant drive it; the setting is prefs.voix.
import { sendForBlob } from '../api/http';
import { dictation } from '../dictation.svelte';
import { t } from '../i18n';
import { prefs } from '../prefs.svelte';
import { session } from '../session.svelte';
import { dites } from './oreille';
import { choixVoix, estPanne, morceaux, voixLocale } from './phrases';
import { Sons } from './sons';

/** A sentence that has not started after this long is given up, without a word on the screen. */
const DEPART_MS = 3000;
/** The silence after each sound of the server (the last one too): the long pause between two sentences. */
const PAUSE_MS = 300;
/** The wait for a sound that is not there shows only after this long (no flicker between two pieces). */
const ATTENTE_MS = 250;

/** What is said: a text, and the index of the displayed sentence it belongs to (the one that is lit). */
interface Texte {
  ligne: number;
  texte: string;
}

/** Who is being read: the bubble of an explanation, or the assistant (an answer, or the zones it lights). */
export type Qui = 'bulle' | 'assistant';

export interface Lecture {
  /** Who asks; the bubble when absent. A new reading cuts the one of the other, whose `fin` is not called. */
  qui?: Qui;
  /** The sentence to start with (Resume starts again from the one that was read). */
  de?: number;
  /** Called when the last sentence is done, not when the reading is stopped. */
  fin?: () => void;
  /** The breath between the last sentence and `fin`, in ms (none by default). */
  souffle?: number;
  /** The sentences of the next step, asked to the server as soon as the last sentence of this one is asked. */
  ensuite?: () => string[] | undefined;
}

class Voix {
  private voix = $state.raw<SpeechSynthesisVoice[]>([]);
  /** Silenced until the next opening, the setting left as it is. */
  private tu = $state(false);
  etat = $state<'repos' | 'lecture' | 'pause'>('repos');
  /** The index of the sentence read (or paused on); -1 at rest. */
  ligne = $state(-1);
  /** Who is reading now (null at rest). */
  qui = $state<Qui | null>(null);
  /** A sound of the server is awaited (asked, not there yet, for 250 ms). */
  attend = $state(false);
  private minuteur: ReturnType<typeof setTimeout> | undefined;
  /** The server has a voice. */
  private serveur = $derived(session.info?.assistant?.speech === true);
  /** An installed voice of the browser speaks the language of the interface. */
  private navigateur = $derived(!!voixLocale(this.voix, prefs.lang));
  /** A voice exists: the one of the server, or an installed one of the browser. */
  disponible = $derived(choixVoix(this.serveur, this.navigateur) !== null);
  active = $derived(prefs.voix && this.disponible && !this.tu);

  private jeton = 0;
  private liste: Texte[] = [];
  /** The silence after a sound of the server, and (paused during it) the text that Resume goes on with. */
  private silence: ReturnType<typeof setTimeout> | undefined;
  private apres: number | undefined;
  /** The position of the text read in `liste` (`ligne` is the displayed sentence). */
  private pos = 0;
  private fin: (() => void) | undefined;
  private souffle = 0;
  private garde: ReturnType<typeof setTimeout> | undefined;
  private courante: SpeechSynthesisUtterance | undefined;
  /** The voice of this reading: the server's when it has one (then it alone is heard), else the browser's. */
  private mode: 'serveur' | 'navigateur' = 'navigateur';
  /** The sounds of the server, kept for the page: the next one is asked while the one before is heard. */
  private memoire = new Sons<Blob>(async (texte, lang, signal) => {
    const b = await sendForBlob('/assistant/speech', { text: texte, lang }, signal);
    if (!b.type.startsWith('audio/')) throw new Error('not a sound');
    return b;
  });
  private suite: (() => string[] | undefined) | undefined;
  private audio: HTMLAudioElement | undefined;
  private adresse: string | undefined;
  private dit = false;

  constructor() {
    if (typeof speechSynthesis !== 'undefined' && typeof SpeechSynthesisUtterance !== 'undefined') {
      const maj = () => (this.voix = speechSynthesis.getVoices());
      maj();
      speechSynthesis.addEventListener?.('voiceschanged', maj);
    }
    // The end of the session (logout, 401): nothing is said after it.
    session.onEnd(() => this.arreter());
    if (typeof addEventListener === 'undefined') return;
    addEventListener('pagehide', () => this.arreter());
    // The microphone must not hear the voice.
    $effect.root(() => {
      $effect(() => {
        if (dictation.starting || dictation.state === 'recording') this.arreter();
      });
    });
  }

  /** Reads the sentences, one utterance each, the next on the end of the one before. A reading that was running is cut. */
  lire(phrases: string[], o: Lecture = {}) {
    if (!this.disponible || !phrases.length || dictation.starting || dictation.state === 'recording') return;
    this.mode = choixVoix(this.serveur, this.navigateur) ?? 'navigateur';
    const liste = this.textes(phrases);
    this.couper(phrases);
    this.liste = liste;
    this.fin = o.fin;
    this.souffle = o.souffle ?? 0;
    this.suite = o.ensuite;
    this.qui = o.qui ?? 'bulle';
    if (!liste.length) {
      // Nothing to say: the end comes at once, and no reading stays.
      const fin = this.fin;
      this.repos();
      fin?.();
      return;
    }
    // `de` is a displayed sentence: the reading starts at its first text (or the next one that has some).
    const de = Math.max(0, Math.min(o.de ?? 0, phrases.length - 1));
    const k = liste.findIndex((x) => x.ligne >= de);
    const d = k < 0 ? liste.length - 1 : k;
    this.dire(d, this.jeton);
    if (this.mode === 'serveur') {
      // Everything of this step is asked at once (the first sound alone leaves first), then the next step.
      for (let j = d + 1; j < liste.length; j++) this.son(j).catch(() => {});
      this.preparer(this.suite?.());
    }
  }

  /** Cancels what is said, and makes any end of it that comes late harmless (one token per reading). The sounds already asked for the
   * reading that begins are kept. */
  private couper(suivantes: string[] = []) {
    this.jeton++;
    clearTimeout(this.garde);
    clearTimeout(this.silence);
    this.silence = this.apres = undefined;
    this.finAttente();
    this.memoire.couper(this.textes(suivantes).map((x) => x.texte), prefs.lang);
    this.libere();
    if (typeof speechSynthesis !== 'undefined') speechSynthesis.cancel();
  }

  /** The sound that plays is stopped and its address freed. */
  private libere() {
    const a = this.audio;
    this.audio = undefined;
    if (a) {
      a.onended = a.onerror = null;
      a.pause();
      a.removeAttribute('src');
    }
    if (this.adresse) URL.revokeObjectURL(this.adresse);
    this.adresse = undefined;
  }

  private dire(k: number, jeton: number) {
    if (k >= this.liste.length) {
      this.finir(k, jeton);
      return;
    }
    this.pos = k;
    this.ligne = this.liste[k].ligne;
    this.etat = 'lecture';
    if (this.mode === 'serveur') {
      this.direServeur(k, jeton);
      return;
    }
    // Never a sentence without an installed voice of the language of the interface (it may have changed since the start): the browser
    // is not left to pick one.
    const v = voixLocale(this.voix, prefs.lang);
    if (!v) {
      this.arreter();
      return;
    }
    const u = new SpeechSynthesisUtterance(this.liste[k].texte);
    u.voice = v;
    u.lang = v.lang;
    let parti = false;
    u.onstart = () => {
      parti = true;
      clearTimeout(this.garde);
    };
    u.onend = () => {
      if (jeton !== this.jeton) return;
      clearTimeout(this.garde);
      this.dire(k + 1, jeton);
    };
    u.onerror = () => {
      if (jeton === this.jeton) this.arreter();
    };
    this.garde = setTimeout(() => {
      if (!parti && jeton === this.jeton) this.arreter();
    }, DEPART_MS);
    this.courante = u; // kept: a browser may drop an utterance nobody holds
    speechSynthesis.speak(u);
  }

  /** The texts of displayed sentences, in order, each with the index of its sentence. */
  private textes(phrases: string[]): Texte[] {
    const l = phrases.flatMap((p, ligne) => dites(p, prefs.lang).map((texte) => ({ ligne, texte })));
    return choixVoix(this.serveur, this.navigateur) === 'serveur' ? morceaux(l, prefs.lang) : l;
  }

  /** The wait shows after a short while, as long as the sound is not there. */
  private attendre(jeton: number) {
    clearTimeout(this.minuteur);
    this.minuteur = setTimeout(() => {
      if (jeton === this.jeton && this.etat === 'lecture') this.attend = true;
    }, ATTENTE_MS);
  }

  private finAttente() {
    clearTimeout(this.minuteur);
    this.attend = false;
  }

  /** The piece asked last by `amorcer`: once, even when it failed (the answer goes on being written). */
  private amorce = '';

  /** Asks the first piece of a sentence that will be read soon (the assistant writes its answer). Nothing while something is read. */
  amorcer(phrases: string[]) {
    if (!phrases.length || !this.active || this.etat !== 'repos' || choixVoix(this.serveur, this.navigateur) !== 'serveur') return;
    const texte = this.textes(phrases)[0]?.texte;
    if (!texte || texte === this.amorce) return;
    this.amorce = texte;
    this.memoire.obtenir(texte, prefs.lang).catch(() => {});
  }

  /** The sound of a text: from the memory of the page, or asked (once more after a short wait if it fails). */
  private son(k: number, presse = false): Promise<Blob> {
    return this.memoire.obtenir(this.liste[k].texte, prefs.lang, presse);
  }

  /** Asks the sounds of sentences that will be read soon (the next step), without a word if they fail: their turn will tell. */
  preparer(phrases: string[] | undefined) {
    if (!phrases?.length || this.mode !== 'serveur' || this.etat === 'repos') return;
    for (const x of this.textes(phrases)) this.memoire.obtenir(x.texte, prefs.lang).catch(() => {});
  }

  private direServeur(k: number, jeton: number) {
    const p = this.son(k, true); // its turn: before what is prepared, even when it failed once
    this.attendre(jeton);
    p.then(
      (blob) => {
        if (jeton !== this.jeton) return;
        this.finAttente();
        this.libere();
        const a = new Audio();
        this.adresse = URL.createObjectURL(blob);
        a.src = this.adresse;
        a.onended = () => {
          if (jeton !== this.jeton) return;
          this.libere();
          this.pauseApres(k + 1, jeton);
        };
        a.onerror = () => {
          if (jeton === this.jeton) this.echec(k, jeton);
        };
        this.audio = a;
        if (this.etat === 'lecture') a.play().catch((e) => this.refuse(e, k, jeton));
      },
      () => {
        if (jeton === this.jeton) this.echec(k, jeton);
      },
    );
  }

  /** The silence after a sound; paused during it, the reading waits there and Resume goes on with the text that follows. */
  private pauseApres(k: number, jeton: number) {
    // After a comma or no mark: no silence (the call has its own); after the end of a sentence: the long pause.
    const delai = /[.!?…]$/.test(this.liste[k - 1]?.texte ?? '') ? PAUSE_MS : 0;
    this.silence = setTimeout(() => {
      this.silence = undefined;
      if (jeton !== this.jeton) return;
      if (this.etat === 'pause') this.apres = k;
      else this.dire(k, jeton);
    }, delai);
  }

  /** The end of the reading, after its breath when something follows: until then it is still a reading (Escape silences it, Pause holds it). */
  private finir(k: number, jeton: number) {
    const bout = () => {
      const fin = this.fin;
      this.repos();
      fin?.();
    };
    if (!this.souffle) return bout();
    this.silence = setTimeout(() => {
      this.silence = undefined;
      if (jeton !== this.jeton) return;
      if (this.etat === 'pause') this.apres = k;
      else bout();
    }, this.souffle);
  }

  /** A sound that does not start: cut (nothing), refused by the browser before any gesture of the person (silence), or a failure. */
  private refuse(e: unknown, k: number, jeton: number) {
    if (jeton !== this.jeton || !estPanne(e)) return;
    if ((e as { name?: unknown })?.name === 'NotAllowedError') this.arreter();
    else this.echec(k, jeton);
  }

  /** The sound failed twice: the reading stops (the voice of the browser never takes over), told once; the next step tries again. */
  private echec(_k: number, _jeton: number) {
    this.avis();
    this.arreter();
  }

  /** One line, once for the page: a status that fades, so that nothing stays on the screen. */
  private avis() {
    if (this.dit || typeof document === 'undefined') return;
    this.dit = true;
    const el = document.createElement('div');
    el.setAttribute('role', 'status');
    el.dataset.testid = 'voix-echec';
    el.textContent = t('aide.voix.echec');
    el.style.cssText = 'position:fixed;inset-block-end:var(--s4);inset-inline-start:50%;transform:translateX(-50%);z-index:60;padding:var(--s2) var(--s3);border-radius:var(--r2);background:var(--surface);color:var(--text);border:1px solid var(--border-strong);font-size:var(--t3)';
    document.body.append(el);
    setTimeout(() => el.remove(), 6000);
  }

  private repos() {
    this.finAttente();
    this.etat = 'repos';
    this.ligne = -1;
    this.qui = null;
    this.liste = [];
    this.fin = undefined;
    this.courante = undefined;
  }

  /** Pause: the browser's own pause is not safe everywhere, so the sentence is cut and kept; Resume reads it again from its start. */
  pause() {
    if (this.etat !== 'lecture') return;
    if (this.mode === 'serveur') {
      // The sound stays where it is, and resumes there.
      this.finAttente();
      this.audio?.pause();
      this.etat = 'pause';
      return;
    }
    this.couper();
    this.etat = 'pause';
  }

  reprendre() {
    if (this.etat !== 'pause') return;
    if (this.mode === 'serveur') {
      this.etat = 'lecture';
      const jeton = this.jeton;
      if (this.apres !== undefined) {
        // Paused in the silence after a sound: the text that follows, the one before is not played again.
        const k = this.apres;
        this.apres = undefined;
        this.dire(k, jeton);
        return;
      }
      // Paused before the sound came: it plays on arrival (etat is back to 'lecture').
      if (this.audio) this.audio.play().catch((e) => this.refuse(e, 0, jeton));
      else this.attendre(jeton);
      return;
    }
    this.couper();
    this.dire(this.pos, this.jeton);
  }

  /** Stops, whoever asked; the setting and the next opening are untouched. */
  arreter() {
    if (this.etat === 'repos' && !this.liste.length) return;
    this.couper();
    this.repos();
  }

  /** The person's stop: silent until the next opening (rearmer), the setting left as it is. */
  taire() {
    this.arreter();
    this.tu = true;
  }

  /** A new explanation is opened: the voice speaks again, if the setting says so. */
  rearmer() {
    this.tu = false;
  }
}

export const voix = new Voix();
