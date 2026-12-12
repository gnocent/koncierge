// The date fields that were typed before the zone of the hours changed keep their instant, not their text: the
// text is written again in the new zone (a purge, a replay or a reset must not aim an hour away without a word).
import { untrack } from 'svelte';
import { prefs, type TimeZoneMode } from './prefs.svelte';

/** Calls `rewrite` with the zone the fields were on, each time the zone chosen changes (before the screen is drawn again). */
export function onZoneChange(rewrite: (was: TimeZoneMode) => void) {
  let seen = prefs.zone;
  $effect.pre(() => {
    const now = prefs.zone;
    if (now === seen) return;
    const was = seen;
    seen = now;
    untrack(() => rewrite(was));
  });
}
