// The zone of the hours of the suite (v33, T0a step 1). The time of the day at which the suite runs must not decide its verdict: a
// pass that starts at 23:00 sees "29/11 23:59" where the tests wrote "23:59" (the screens date an hour that is not today's). So the
// browser, the node of the tests and the server (serve.sh inherits the environment) all live in the same fixed-offset zone,
// chosen so that it is 08:00 to 09:00 there when the pass starts: the pass then ends long before its midnight.
// KONCIERGE_E2E_TZ forces a zone (an IANA name). The choice is made once, by the first process that loads this file, and kept in
// that variable: the workers of Playwright inherit it instead of choosing again.

/** The `Etc/GMT±N` zone where it is `hour` o'clock (0 to 23) at the instant `now`. Etc/GMT-3 is UTC+3: the sign is inverted. */
export function zoneWhereHourIs(hour: number, now: number = Date.now()): string {
  const utcHour = new Date(now).getUTCHours();
  let offset = (((hour - utcHour) % 24) + 24) % 24; // 0..23 hours east of UTC
  if (offset > 14) offset -= 24; // the zones go from UTC-12 to UTC+14
  if (offset === 0) return 'Etc/GMT';
  return offset > 0 ? `Etc/GMT-${offset}` : `Etc/GMT+${-offset}`;
}

const forced = process.env.KONCIERGE_E2E_TZ;
/** The zone of the suite: forced, or the one where it is 08:00 to 09:00 at the start of the pass. */
export const suiteZone: string = forced || zoneWhereHourIs(8);
process.env.KONCIERGE_E2E_TZ = suiteZone;
