// The figures of the band of the alerts (v34): worked out from what the API serves, pure, the instant given.
// It imports nothing at run time (lib/alerts pulls the language, which needs the Svelte compiler): the spec reads it with no browser.
import type { AlertList } from './api';

export interface AlertFigures {
  /** The alerts that lasted and go on. */
  running: number;
  /** Those nobody has seen. */
  notSeen: number;
  /** Those someone took. */
  taken: number;
  /** The silences running at `now`: a silence ends at its `until`. */
  silenced: number;
  /** The channels whose last sending failed. */
  failingChannels: number;
}

export function alertFigures(list: AlertList | null | undefined, now: number): AlertFigures {
  // An alert is a problem that lasted: it has an episode (the others are not counted, as in countAlerts).
  const alerts = (list?.items ?? []).filter((a) => a.episode);
  return {
    running: alerts.length,
    notSeen: alerts.filter((a) => a.episode?.status === 'not_seen').length,
    taken: alerts.filter((a) => a.episode?.status === 'taken').length,
    silenced: (list?.silences ?? []).filter((s) => s.until > now).length,
    failingChannels: (list?.channel_settings ?? []).filter((ch) => ch.failing).length,
  };
}
