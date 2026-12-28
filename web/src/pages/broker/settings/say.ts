// How a setting is said on the tab: the word of a value, the origin, and the pictogram of its domain.
import type { BrokerSetting, SettingDomain } from '../../../lib/api/home';
import { rawReadable } from '../../../lib/configRaw';
import { readableText } from '../../../lib/configReadable';
import { t, tn } from '../../../lib/i18n';
import { num } from '../../../lib/format';
import type { Picto } from '../../../lib/pictos';
import { elsewhereOf } from './all';
import { whoDiffers } from './peers';

export const PICTOS: Record<SettingDomain, Picto> = { security: 'shield', groups: 'people', replication: 'copies', storage: 'disk', network: 'net-in', topics: 'messages', broker: 'broker' };

/** `null`: the brokers in question do not hold the key. */
export function sayValue(key: string, v: string | null): string {
  if (v === null) return t('phys.gap.absent');
  if (v === '') return t('phys.gap.empty');
  if (v === 'true' || v === 'false') return t(v === 'true' ? 'bset.yes' : 'bset.no');
  const r = rawReadable(key, v);
  return r ? readableText(r, key) : v;
}

/** The value of this broker, in the form to read that the server gave when it gave one. Never that of a secret. */
export const hereText = (x: BrokerSetting): string =>
  x.state === 'masked' || x.value === undefined ? t('bset.masked') : readableText(x.readable, x.key) || sayValue(x.key, x.value);

/** What the other brokers hold; null: not known. */
export function thereText(x: BrokerSetting, id: number, compared: boolean, unsure: string[], differ: number[] = []): string | null {
  const e = elsewhereOf(x, id, compared, unsure, differ);
  if (e.kind === 'values') return e.values.map((v) => sayValue(x.key, v)).join(', ');
  if (e.kind === 'majority') return t('bset.all.majority', { who: whoDiffers(e.brokers, { t, tn, num }) });
  return e.kind === 'unknown' ? null : t(e.kind === 'own' ? 'bset.all.own' : e.kind === 'release' ? 'bset.all.release' : 'bset.all.same');
}
