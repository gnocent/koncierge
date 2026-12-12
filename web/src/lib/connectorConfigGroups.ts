// v34 C5.15, CO-10: the configuration of a connector as families (connection, conversion, errors, transformations, others), for the readable view of
// the Configuration pane. Pure: it reads the settings already on the sheet. A secret is shown masked by the rule of the product (`secretField`, the
// server having masked it already); a reference to a configuration provider (`${…}`) is shown as it is, it holds no secret.
import { secretField } from './connectSettings';

export const CONFIG_FAMILIES = ['connection', 'conversion', 'errors', 'transforms', 'other'] as const;
export type ConfigFamily = (typeof CONFIG_FAMILIES)[number];

export interface ConfigEntry {
  key: string;
  /** What is shown: the value, or ******** for a secret. */
  shown: string;
  secret: boolean;
  reference: boolean;
}

export interface ConfigGroup {
  family: ConfigFamily;
  entries: ConfigEntry[];
}

const MASK = '********';
const isMasked = (v: string) => v === MASK;
const isReference = (v: string) => /^\$\{.*\}$/.test(v);
const CONNECTION = /(^|\.)(connection|url|uri|host|hostname|hosts|port|user|username|password|passwd|database|endpoint|endpoints|bootstrap|brokers|auth|authentication|ssl|sasl|tls|credentials?|secret|token|region|bucket)(\.|$)/i;

export function familyOf(key: string, secret = false): ConfigFamily {
  if (/^(key|value|header)\.converter(\.|$)/.test(key)) return 'conversion';
  if (/^errors\./.test(key)) return 'errors';
  if (/^(transforms|predicates)(\.|$)/.test(key)) return 'transforms';
  if (secret || CONNECTION.test(key)) return 'connection';
  return 'other';
}

/** The families that hold at least one setting, in the order above; the keys sorted inside each. */
export function connectorConfigGroups(config: Record<string, string> | undefined): ConfigGroup[] {
  const by = new Map<ConfigFamily, ConfigEntry[]>();
  for (const key of Object.keys(config ?? {}).sort()) {
    const value = config![key] ?? '';
    const reference = isReference(value);
    const secret = !reference && (isMasked(value) || secretField(key, ''));
    const family = familyOf(key, secret);
    const entry: ConfigEntry = { key, shown: secret ? MASK : value, secret, reference };
    by.set(family, [...(by.get(family) ?? []), entry]);
  }
  return CONFIG_FAMILIES.filter((f) => by.has(f)).map((family) => ({ family, entries: by.get(family)! }));
}
