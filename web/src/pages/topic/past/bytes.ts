// The line of a bubble that tells a rate of messages of a topic, and its bytes beside it when the mean size of its messages is known.
import { per } from '../../../lib/groupSay';
import { t } from '../../../lib/i18n';
import type { ReadLine } from '../../../lib/readout';
import { andBytes, inBytes } from '../../../lib/volume';

export const rateLine = (key: string, colour: string, name: string, v: number | null | undefined, mean: number | undefined): ReadLine => ({
  key, colour, name,
  value: v === null || v === undefined ? null : t('tpast.rate', { v: per(v) }),
  also: inBytes(v, mean),
  rank: v ?? undefined,
  bytes: v === 0 ? 0 : v && mean ? v * mean : undefined,
});

/** A rate for the column of figures, with its unit and its bytes where they are known. */
export const rateCell = (v: number | null | undefined, mean: number | undefined): string =>
  v === null || v === undefined ? per(v) : andBytes(t('tpast.rate', { v: per(v) }), v, mean);
