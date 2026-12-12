// The words of the photos of an object, in the language of the screen: the singular and the plural come from the counted key.
import { t, tn, type Key, type PluralKey } from './i18n';
import type { Say } from './photoObjects';

export const photoSay: Say = (key, vars, n) => (n === undefined ? t(key as Key, vars) : tn(key as PluralKey, n, vars));
