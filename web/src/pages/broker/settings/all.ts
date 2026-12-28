// « All »: where a setting comes from, the lines shown under a domain or a word, and the lines of the file. Pure.
import type { BrokerSetting, SettingDomain } from '../../../lib/api/home';
import { DOMAIN_ORDER } from './kept.ts';

export type Origin = 'file' | 'broker' | 'cluster' | 'default' | 'unsaid';

/** A past reading keeps no source: it is not guessed. */
export function originOf(source: string | undefined): Origin {
  if (source === 'STATIC_BROKER_CONFIG') return 'file';
  if (source === 'DYNAMIC_BROKER_CONFIG' || source === 'DYNAMIC_BROKER_LOGGER_CONFIG') return 'broker';
  if (source === 'DYNAMIC_DEFAULT_BROKER_CONFIG') return 'cluster';
  return source === 'DEFAULT_CONFIG' ? 'default' : 'unsaid';
}

export const isApart = (x: BrokerSetting): boolean => x.state === 'apart' || x.state === 'waiting';

/** What the square of a setting says. A secret left at its default is a default. */
export type Look = 'odd' | 'veiled' | 'set' | 'plain';
export function lookOf(x: BrokerSetting): Look {
  if (isApart(x)) return 'odd';
  if (x.source === 'DEFAULT_CONFIG' || x.state === 'default') return 'plain';
  return x.state === 'masked' ? 'veiled' : 'set';
}

export interface Filter {
  word: string;
  unticked: Origin[];
}

/** The word is looked for in the key and in the value shown; never in a secret. */
export function matches(x: BrokerSetting, f: Filter): boolean {
  if (f.unticked.includes(originOf(x.source))) return false;
  const word = f.word.trim().toLowerCase();
  return !word || x.key.toLowerCase().includes(word) || (x.state !== 'masked' && !!x.value?.toLowerCase().includes(word));
}

const RANK: Record<Look, number> = { odd: 0, veiled: 2, set: 1, plain: 3 };
const byWorth = (a: BrokerSetting, b: BrokerSetting) => RANK[lookOf(a)] - RANK[lookOf(b)] || a.key.localeCompare(b.key);

export interface DomainBox {
  domain: SettingDomain;
  total: number;
  hits: number;
  squares: { key: string; look: Look; hit: boolean }[];
}
export function domainsOf(settings: BrokerSetting[], f: Filter): DomainBox[] {
  return DOMAIN_ORDER.map((domain) => {
    const squares = settings.filter((x) => x.domain === domain).sort(byWorth).map((x) => ({ key: x.key, look: lookOf(x), hit: matches(x, f) }));
    return { domain, total: squares.length, hits: squares.filter((s) => s.hit).length, squares };
  }).filter((d) => d.total);
}

/** The domain of the address, else the first that holds a setting apart, else the replication. */
export function domainOf(settings: BrokerSetting[], asked: string | null): SettingDomain | undefined {
  const held = DOMAIN_ORDER.filter((d) => settings.some((x) => x.domain === d));
  return held.find((d) => d === asked) ?? held.find((d) => settings.some((x) => x.domain === d && isApart(x))) ?? held.find((d) => d === 'replication') ?? held[0];
}

/** With a word typed, what it touches in every domain; else the domain chosen. */
export function rowsOf(settings: BrokerSetting[], f: Filter, domain: SettingDomain | undefined): BrokerSetting[] {
  const word = f.word.trim();
  return settings.filter((x) => (word || x.domain === domain) && matches(x, f)).sort(byWorth);
}

/** What the other brokers hold. Nothing is said « the same » without a comparison that was made, of this key too. */
export type Elsewhere = { kind: 'values'; values: (string | null)[] } | { kind: 'majority'; brokers: number[] } | { kind: 'release' | 'same' | 'own' | 'unknown' };
/** `differ`: the other brokers that are not with the majority on this key. */
export function elsewhereOf(x: BrokerSetting, id: number, compared: boolean, unsure: string[] = [], differ: number[] = []): Elsewhere {
  if (x.state === 'own') return { kind: 'own' };
  if (x.state === 'masked' || unsure.includes(x.key)) return { kind: 'unknown' };
  if (isApart(x)) {
    const values = (x.held ?? []).filter((h) => !h.brokers.includes(id)).map((h) => (h.absent ? null : h.value));
    return values.length ? { kind: 'values', values } : { kind: 'unknown' };
  }
  if (!compared) return { kind: 'unknown' };
  if (differ.length) return { kind: 'majority', brokers: differ };
  // At its default, another release may hold another value there: that is no gap, and no « same » either.
  return { kind: x.state === 'default' ? 'release' : 'same' };
}

/** The lines of the file: a secret and the path of a key store keep their key and say `masked`, without any value. */
export function exportRows(rows: BrokerSetting[]) {
  return rows.map((x) => {
    const hidden = x.state === 'masked' || !!x.path;
    return {
      key: x.key,
      domain: x.domain,
      value: hidden ? null : (x.value ?? null),
      default: hidden ? null : (x.default ?? null),
      source: x.source ?? null,
      state: hidden ? 'masked' : x.state,
      hot: x.hot ?? null,
    };
  });
}
