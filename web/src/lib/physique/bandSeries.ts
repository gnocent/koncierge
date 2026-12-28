// v34 P1 a3b: the micro-curves of the band of the home (produced, read, storage), as pure data (no clock, no store, no rune).
// The cluster has no series of its own: the series of its brokers are read once (`grid`, many keys) and summed by column here.
// Produced and read are the rate of each broker (`broker_rate`: the agent where it measured, the estimate of the partitions it leads elsewhere); the storage is the disk each broker holds.

export type BandKey = 'produced' | 'read' | 'storage';
export const BAND_KEYS: BandKey[] = ['produced', 'read', 'storage'];

/** The kind of series and the key of one broker, for each quantity of the band. */
export const bandSource = (q: BandKey, id: number): { kind: 'broker_rate' | 'broker_disk'; key: string } =>
  q === 'produced' ? { kind: 'broker_rate', key: `${id}|messages_in` } : q === 'read' ? { kind: 'broker_rate', key: `${id}|bytes_out` } : { kind: 'broker_disk', key: String(id) };

export interface BandSerie {
  cells: (number | null)[];
  /** The columns whose sum is a floor: one of the rows summed there leaves out messages of unknown size. */
  partial: number[];
  from: number;
  step: number;
}

/**
 * The series of the cluster: the sum of the rows of its brokers, column by column. A column where no broker has a measure stays null (never 0);
 * no series (undefined) when fewer than two columns have one, since a curve needs two points.
 */
export function sumSeries(rows: ((number | null)[] | null | undefined)[], from: number, step: number, partials: (number[] | undefined)[] = []): BandSerie | undefined {
  const width = Math.max(0, ...rows.map((r) => r?.length ?? 0));
  const cells: (number | null)[] = [];
  const partial: number[] = [];
  for (let i = 0; i < width; i++) {
    let sum: number | null = null;
    for (const r of rows) {
      const v = r?.[i];
      if (v !== null && v !== undefined) sum = (sum ?? 0) + v;
    }
    cells.push(sum);
    if (sum !== null && partials.some((p) => p?.includes(i))) partial.push(i);
  }
  return cells.filter((v) => v !== null).length >= 2 ? { cells, partial, from, step } : undefined;
}
