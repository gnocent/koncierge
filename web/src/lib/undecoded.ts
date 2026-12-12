import type { ShownValue } from './api';
import { t } from './i18n';

/** Why bytes that have the header of the registry stay in hexadecimal, in words; the server's English sentence is for the bubble. */
export const undecodedWords = (v: ShownValue): string => (v.undecoded_why ? t(`messages.why.${v.undecoded_why}`) : (v.undecoded ?? ''));
