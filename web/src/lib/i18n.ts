// UI catalogues. French is the reference; the English catalogue is typed on
// its keys, so a missing translation does not compile.
import { num } from './format';
import { prefs } from './prefs.svelte';
import * as common from './i18n/common';
import * as home from './i18n/home';
import * as topics from './i18n/topics';
import * as groups from './i18n/groups';
import * as messages from './i18n/messages';
import * as compare from './i18n/compare';
import * as alerts from './i18n/alerts';
import * as dashboard from './i18n/dashboard';
import * as ecosystem from './i18n/ecosystem';
import * as schemas from './i18n/schemas';
import * as actions from './i18n/actions';
import * as placement from './i18n/placement';
import * as moves from './i18n/moves';
import * as chrono from './i18n/chrono';
import * as approvals from './i18n/approvals';
import * as security from './i18n/security';
import * as flow from './i18n/flow';
import * as platform from './i18n/platform';
import * as settings from './i18n/settings';
import * as wizard from './i18n/wizard';
import * as operations from './i18n/operations';
import * as remedies from './i18n/remedies';
import * as refusals from './i18n/refusals';
import * as compose from './i18n/compose';
import * as zones from './i18n/zones';
import * as checks from './i18n/checks';
import * as frame from './i18n/frame';
import * as bricks from './i18n/bricks';
import * as donnees from './i18n/donnees';
import * as physique from './i18n/physique';
import * as sujets from './i18n/sujets';
import * as menage from './i18n/menage';

const fr = {
  ...common.fr,
  ...home.fr,
  ...topics.fr,
  ...groups.fr,
  ...messages.fr,
  ...compare.fr,
  ...alerts.fr,
  ...dashboard.fr,
  ...ecosystem.fr,
  ...schemas.fr,
  ...actions.fr,
  ...placement.fr,
  ...moves.fr,
  ...chrono.fr,
  ...approvals.fr,
  ...security.fr,
  ...flow.fr,
  ...platform.fr,
  ...settings.fr,
  ...wizard.fr,
  ...operations.fr,
  ...remedies.fr,
  ...refusals.fr,
  ...compose.fr,
  ...zones.fr,
  ...checks.fr,
  ...frame.fr,
  ...bricks.fr,
  ...donnees.fr,
  ...physique.fr,
  ...sujets.fr,
  ...menage.fr,
};

type Key = keyof typeof fr;

/** A word with its two forms in the catalogues: key.one and key.other. */
type Stem<K> = K extends `${infer S}.one` ? S : never;
export type PluralKey = Stem<Key>;

const en: Record<Key, string> = {
  ...common.en,
  ...home.en,
  ...topics.en,
  ...groups.en,
  ...messages.en,
  ...compare.en,
  ...alerts.en,
  ...dashboard.en,
  ...ecosystem.en,
  ...schemas.en,
  ...actions.en,
  ...placement.en,
  ...moves.en,
  ...chrono.en,
  ...approvals.en,
  ...security.en,
  ...flow.en,
  ...platform.en,
  ...settings.en,
  ...wizard.en,
  ...operations.en,
  ...remedies.en,
  ...refusals.en,
  ...compose.en,
  ...zones.en,
  ...checks.en,
  ...frame.en,
  ...bricks.en,
  ...donnees.en,
  ...physique.en,
  ...sujets.en,
  ...menage.en,
};

const catalogues: Record<'fr' | 'en', Record<Key, string>> = { fr, en };

export type { Key };

/** Translates key, substituting {name} placeholders. */
export function t(key: Key, vars: Record<string, string | number> = {}): string {
  let s: string = catalogues[prefs.lang][key] ?? key;
  for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return s;
}

/** « de » before a name, elided before a vowel (« d’Atelier »); « of » in English, which elides nothing. */
export function de(name: string): string {
  if (prefs.lang !== 'fr') return `of ${name}`;
  return /^[aeiouyàâäéèêëîïôöùûü]/i.test(name) ? `d’${name}` : `de ${name}`;
}

/** Translates a counted word: {n} is the number, formatted. French takes the singular at 0. */
export function tn(key: PluralKey, n: number, vars: Record<string, string | number> = {}): string {
  const one = prefs.lang === 'fr' ? n <= 1 : n === 1;
  return t(`${key}.${one ? 'one' : 'other'}` as Key, { ...vars, n: num(n) });
}

/** A counted word under a key built at run time: the plural form if the catalogue has it, else fallback. */
export function tnk(key: string, n: number, vars: Record<string, string | number> = {}, fallback = ''): string {
  const one = prefs.lang === 'fr' ? n <= 1 : n === 1;
  return tk(`${key}.${one ? 'one' : 'other'}`, { ...vars, n: num(n) }, fallback);
}

/** Translates a key built at run time (e.g. from an API code), or returns fallback. */
export function tk(key: string, vars: Record<string, string | number> = {}, fallback = key): string {
  if (!(key in fr)) return fallback;
  return t(key as Key, vars);
}
