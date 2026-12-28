// A rate of a consumer group as its bubbles say it: the messages, then their bytes where the size of the messages is known.
import { sizeOf, type Row, type Sums } from './groupModel';
import { per } from './groupSay';
import { t } from './i18n';
import { andBytes, pacedBytes } from './volume';
import type { Weight } from './weight';

/** « 5,7 msg/s, ≈ 8,8 Kio/s »: what a partition, or what is summed of several, reads now, or what is produced on it. */
export function rated(of: Row | Pick<Sums, 'rows' | 'partitions' | 'sizes' | 'read' | 'produced'>, side: 'read' | 'produced'): string {
  const size = sizeOf('rows' in of ? of : { rows: [of], partitions: 1 }, side);
  return andBytes(t('gmembersTab.rate', { v: per(of[side]) }), of[side], size?.mean, size?.short);
}

/** Parts of a consumer group, with the two rates said of each. */
export type Paced = { of: Pick<Sums, 'rows' | 'partitions' | 'sizes'>; read: number | null; produced: number | null };

/** The partitions of a sum whose two rates are known: those that `paceOf` compares. */
export const inPairs = (of: Paced['of']): Paced['of'] => {
  if (!of.rows.length || of.rows.length < of.partitions) return of;
  const rows = of.rows.filter((r) => r.read !== null && r.produced !== null);
  return { rows, partitions: rows.length };
};

/** What they read of what is produced for them, all together, in bytes; nothing when a rate is not measured, or when no size is known. */
export function paced(parts: Paced[]): string | undefined {
  const side = (s: 'read' | 'produced'): Weight => {
    const all: Weight = { sum: 0, known: parts.length > 0 && parts.every((x) => x[s] !== null), short: false };
    for (const x of parts) {
      const size = x[s] ? sizeOf(x.of, s) : null;
      if (size) all.sum += x[s]! * size.mean;
      all.short ||= x[s] ? (size?.short ?? true) : false;
    }
    return all;
  };
  return pacedBytes(side('read'), side('produced'));
}
