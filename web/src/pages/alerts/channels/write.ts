// What the screen of the channels writes: the settings of a channel (alerts.notify, in force without a restart). The calls of the
// settings are given, so that it is tested outside the browser.
import type { ChannelSetting } from '../../../lib/api/alerts';
import { withChannel, type ChannelEntry } from '../../../lib/channels.ts';
import type { settingsApi } from '../../../lib/settings';

type Api = Pick<typeof settingsApi, 'section' | 'save'>;
export type Notify = { public_url?: string; channels?: ChannelEntry[] };
export type Written = { ok: true } | { ok: false; error: unknown };

/** An interval as the settings write it. */
export const goDuration = (ms: number): string => (ms === 0 ? '0' : ms % 3_600_000 === 0 ? `${ms / 3_600_000}h` : `${ms / 60_000}m`);

/** Writes a change of the section alerts, on the version read just before; a refusal is returned, and nothing is changed. */
export async function write(api: Api, change: (notify: Notify) => void): Promise<Written> {
  try {
    const cur = await api.section('alerts');
    const value = (cur.value ?? {}) as { notify?: Notify };
    value.notify ??= {};
    change(value.notify);
    await api.save('alerts', { value, base_version: cur.base_version });
    return { ok: true };
  } catch (error) {
    return { ok: false, error };
  }
}

/** The change alone is laid over the entry read: what the screen holds may be older than the settings. */
export const setChannel = (api: Api, c: ChannelSetting, change: Partial<ChannelEntry>): Promise<Written> =>
  write(api, (n) => {
    n.channels = withChannel(n.channels, c.channel, change);
  });
