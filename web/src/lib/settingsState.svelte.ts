// The sections of the settings and the versions in force, read once for the page of the settings and for the strip that says a restart
// is asked, which every page of a super administrator shows: the two read the same state, which the page reads again after a change.
import { ApiError } from './api';
import { settingsApi, type SettingsOverview } from './settings';

class SettingsState {
  overview = $state.raw<SettingsOverview | null>(null);
  /** Why it could not be read, other than a 404 (the role is gone: the session says so). */
  failure = $state('');

  /** Reads it again; false when the server answered 404, which the caller takes for a role that is gone. */
  async refresh(): Promise<boolean> {
    try {
      this.overview = await settingsApi.overview();
      this.failure = '';
      return true;
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        this.overview = null;
        return false;
      }
      this.failure = (e as Error).message;
      return true;
    }
  }
}

export const settingsState = new SettingsState();
