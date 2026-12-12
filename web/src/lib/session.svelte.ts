// Session of the UI: mode, user, role (the one on the clusters without a role of their own), CSRF token; the language and theme
// follow the account.
import { sessionApi, setCSRF, setUnauthorizedHandler, type SessionInfo } from './api';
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
      forgetFilters();
      noteDraft.clearAll();
      lastReads.clear();
      draft.clear();
      if (this.info) this.info = { ...this.info, authenticated: false };
    });
    prefs.onChange = (lang, theme) => {
      // Accounts only; failures keep the browser copy.
      if (this.info?.authenticated && this.info.mode !== 'none') sessionApi.savePrefs(lang, theme).catch(() => {});
    };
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
      forgetFilters();
      noteDraft.clearAll();
      lastReads.clear();
      draft.clear();
      await this.load();
    }
  }
}

export const session = new Session();
