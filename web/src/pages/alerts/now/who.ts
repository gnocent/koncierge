// Who takes care of an alert going on, for its line. A silence or an operation is said before the wait: nothing will leave then.
import type { ChannelSetting, FollowedAlert } from '../../../lib/api/alerts';
import { hears } from '../../../lib/alerts.ts';
import { shortTime } from '../../../lib/format.ts';
import { atTime, type Words } from './top.ts';

export function whoSaid(a: FollowedAlert, channels: ChannelSetting[] | null | undefined, minDuration: number, now: number, { t }: Words): string {
  if (a.gone) return t('anow.who.ending');
  if (a.silenced) return t('anow.who.silence', { time: a.silence ? atTime(a.silence.until, now) : '' });
  if (a.episode?.taken) return `${a.episode.taken.by}, ${atTime(a.episode.taken.at, now)}`;
  if (a.expected) return t('anow.who.expected');
  if (a.episode) return t('anow.who.nobody');
  // Channels not said by the server: the hour stands.
  if (channels !== undefined && !channels?.some((c) => hears(c.min_severity, a.severity))) return t('anow.who.waitingNowhere');
  return t('anow.who.waiting', { time: shortTime(a.since + minDuration) });
}
