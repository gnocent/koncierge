// Session of the UI: mode, user, role (the one on the clusters without a role of their own), CSRF token; the language and theme
// follow the account.
import { sessionApi, setCSRF, setUnauthorizedHandler, type SessionInfo } from './api';
import { lecteur } from './aide/lecteur.svelte';
import { draft } from './draft.svelte';
import { lastReads } from './messages/lastReads.svelte';
import { noteDraft } from './noteDraft.svelte';
import { forgetFilters } from './messages/recall';
import { prefs } from './prefs.svelte';

// A server that does not answer for the session is asked again this often.
const RETRY_MS = 5_000;

class Session {
  info = $state<SessionInfo | null>(null);
  /** Why the session could not be read, while it is asked again. */
  failed = $state('');
  loaded = $derived(this.info !== null);
  needsLogin = $derived(this.info !== null && !this.info.authenticated);

  constructor() {
    setUnauthorizedHandler(() => {
      this.ended();
      if (this.info) this.info = { ...this.info, authenticated: false };
    });
    prefs.onChange = (lang, theme) => {
      // Accounts only; failures keep the browser copy.
      if (this.info?.authenticated && this.info.mode !== 'none') sessionApi.savePrefs(lang, theme).catch(() => {});
    };
  }

  private endHooks: (() => void)[] = [];

  /** Called each time the session ends (logout, 401): the voice registers here, so that this file does not import it. */
  onEnd(f: () => void) {
    this.endHooks.push(f);
  }

  /** The one place where a session ends: what belongs to it is forgotten, the voice is silent and the explanation closed (its veil
   * would come back after the next login). */
  private ended() {
    forgetFilters();
    noteDraft.clearAll();
    lastReads.clear();
    draft.clear();
    lecteur.fermer();
    this.endHooks.forEach((f) => f());
  }

  /** The account says the guided tour was offered (the browser says it too, lib/aide/visite). */
  tourSeen = $derived(!!this.info?.prefs?.tour_seen);

  /** Tells the account that the tour was offered. Accounts only; a failure keeps the browser copy. */
  markTourSeen() {
    if (!this.info?.authenticated || this.info.mode === 'none' || this.tourSeen) return;
    this.info = { ...this.info, prefs: { lang: prefs.lang, theme: prefs.theme, tour_seen: true } };
    sessionApi.saveTourSeen().catch(() => {});
  }

  private retry: ReturnType<typeof setTimeout> | undefined;

  async load() {
    clearTimeout(this.retry);
    try {
      this.set(await sessionApi.get());
      this.failed = '';
    } catch (e) {
      // Nothing is made up of a server that does not answer: asked again.
      this.failed = (e as Error).message || String(e);
      this.retry = setTimeout(() => void this.load(), RETRY_MS);
    }
  }

  set(i: SessionInfo) {
    this.info = i;
    setCSRF(i.csrf ?? '');
    if (i.prefs) prefs.apply(i.prefs.lang, i.prefs.theme);
  }

  async login(user: string, password: string) {
    this.set(await sessionApi.login(user, password));
    await this.load(); // brings the account preferences
  }

  async logout() {
    try {
      await sessionApi.logout();
    } finally {
      this.ended();
      await this.load();
    }
  }
}

export const session = new Session();
