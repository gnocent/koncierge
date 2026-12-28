// The settings of a connector in four families, as one reads them (what it reads, where it writes, in what shape, how it runs), the rest
// apart; a secret masked, the faulty setting marked. Pure: the words are given, no Svelte, no DOM.
import type { ConnectCause } from '../../lib/api/ecosystem';
import { secretField } from '../../lib/connectSettings.ts';
import type { t } from '../../lib/i18n';

export interface Words { t: typeof t }

export const FAMILIES = ['reads', 'writes', 'form', 'runs', 'other'] as const;
export type Family = (typeof FAMILIES)[number];

export interface Setting {
  key: string;
  shown: string;
  /** The cause of a failure names it. */
  hot: boolean;
  /** Not set by the connector: what the workers give. */
  inherited: boolean;
}

export const MASK = '********';
/** A reference to a configuration provider holds no secret. */
export const isReference = (value: string) => /^\$\{.*\}$/.test(value);
const hidden = (key: string, value: string) => !isReference(value) && (value === MASK || secretField(key, ''));

const FORM = /(^|\.)(converter|format|flush|storage|rotate|partitioner|compression)(\.|$)|^(transforms|predicates)(\.|$)/;
const RUNS = /^(name|connector\.class|tasks\.max)$|^(errors|consumer|producer|admin|offset)\./;
/** The other end: the store of a sink, the database of a source. */
const FAR = /^(s3|connection|database|elasticsearch|hdfs|gcs|azure|mongodb|redis|snowflake|bigquery|jms|mqtt|sftp|http)\.|^(table|index|collection|bucket)(\.|$)/;

export function familyOf(key: string, type: 'source' | 'sink'): Family {
  if (FORM.test(key)) return 'form';
  if (RUNS.test(key)) return 'runs';
  const topic = /^topics?(\.|$)/.test(key);
  if (type === 'sink') return topic ? 'reads' : FAR.test(key) ? 'writes' : 'other';
  return topic ? 'writes' : FAR.test(key) ? 'reads' : 'other';
}

export function settings({ config, type, causes, words }: { config: Record<string, string>; type: 'source' | 'sink'; causes?: ConnectCause[]; words: Words }): { family: Family; entries: Setting[] }[] {
  const faulty = new Set((causes ?? []).map((c) => c.setting).filter(Boolean));
  const all: Setting[] = Object.keys(config).sort().map((key) => ({ key, shown: hidden(key, config[key]) ? MASK : config[key], hot: faulty.has(key), inherited: false }));
  // The two converters are always said: without its own, a connector takes that of the workers.
  for (const key of ['value.converter', 'key.converter']) {
    if (Object.keys(config).length && !(key in config)) all.push({ key, shown: words.t('csheet.cfg.inherited'), hot: false, inherited: true });
  }
  return FAMILIES.map((family) => ({ family, entries: all.filter((e) => familyOf(e.key, type) === family) })).filter((g) => g.entries.length);
}

/** The settings as they are sent to Connect, the secrets masked: what « Brut » shows and copies. */
export function rawSettings(config: Record<string, string>): string {
  return JSON.stringify(Object.fromEntries(Object.entries(config).map(([k, v]) => [k, hidden(k, v) ? MASK : v])), null, 2);
}
