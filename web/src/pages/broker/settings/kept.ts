// « Set, the same everywhere »: what was set on purpose and does not set the broker apart, in the order it is worth reading. Pure.
import type { BrokerSetting, SettingDomain } from '../../../lib/api/home';

export const DOMAIN_ORDER: SettingDomain[] = ['network', 'storage', 'replication', 'topics', 'groups', 'security', 'broker'];

/** `far`: another value than the default; `plain`: the default, written down; `veiled`: a secret; `own`: each broker's own. */
export type KeptKind = 'far' | 'plain' | 'veiled' | 'own';
export interface Kept {
  setting: BrokerSetting;
  kind: KeptKind;
}

const RANK: Record<KeptKind, number> = { far: 0, plain: 1, veiled: 2, own: 3 };

const kindOf = (x: BrokerSetting): KeptKind =>
  x.state === 'masked' ? 'veiled' : x.state === 'own' ? 'own' : x.default !== undefined && x.default !== x.value ? 'far' : 'plain';

/** A key that cannot be compared (`unsure`) is not said to be the same. */
export function keptOf(settings: BrokerSetting[], unsure: string[] = []): Kept[] {
  return settings
    .filter((x) => x.state === 'same' || ((x.state === 'own' || x.state === 'masked') && x.source !== 'DEFAULT_CONFIG'))
    .filter((x) => !unsure.includes(x.key))
    .map((setting) => ({ setting, kind: kindOf(setting) }))
    .sort((a, b) => RANK[a.kind] - RANK[b.kind] || DOMAIN_ORDER.indexOf(a.setting.domain) - DOMAIN_ORDER.indexOf(b.setting.domain) || a.setting.key.localeCompare(b.setting.key));
}
