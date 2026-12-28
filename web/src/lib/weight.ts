// Bytes per second added up beside a rate of messages. Pure, without an import: the models of the drawings are read by the unit tests as they are.

/** Bytes per second added up along the parts of a rate: `known` once a part gives them, `short` when a part with a rate does not, or gives a floor. */
export interface Weight {
  sum: number;
  known: boolean;
  short: boolean;
}
type Part = { rate: number; bytes_rate?: number; bytes_partial?: boolean; rate_partial?: boolean };
export const weightOf = (parts: Part[]): Weight => ({
  sum: parts.reduce((s, x) => s + (x.bytes_rate ?? 0), 0),
  known: parts.some((x) => x.bytes_rate !== undefined),
  short: parts.some((x) => x.bytes_partial || x.rate_partial || (x.bytes_rate === undefined && x.rate > 0)),
});
export const addWeights = (all: Weight[]): Weight => ({ sum: all.reduce((s, w) => s + w.sum, 0), known: all.some((w) => w.known), short: all.some((w) => w.short) });
