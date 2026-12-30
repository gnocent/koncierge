// What an election of preferred leaders did, told from its result: the partitions elected, those Kafka refused (one sentence per
// code), those with no answer and those not sent. Pure: the words are given, so that it is tested without the catalogue.

/** The result of an election as the server keeps it; an older one has no `refused`, only the number `failed`. */
export type ElectResult = {
  elected?: number;
  failed?: number;
  refused?: { code: string; n: number; objects?: string[] }[];
  unknown?: number;
  not_sent?: number;
  not_started?: number;
  job_error?: string;
};

export type ElectWords = {
  elected: (n: number) => string;
  /** The older sentence, for a result that has only `failed`. */
  refusedOld: (n: number) => string;
  /** A group of refusals: the number, the names (three at most, then « and n more »), the code. */
  refused: (n: number, names: string, code: string) => string;
  unknown: (n: number) => string;
  notSent: (n: number) => string;
  /** The partitions whose order of replicas was not changed: the job did not start. */
  notStarted: (n: number) => string;
  more: (n: number) => string;
};

const NAMED = 3;

/** `text`: the parts joined by a space; `more`: there is something to read besides the elected, the Journal says it. */
export function electSaid(result: ElectResult | undefined, w: ElectWords): { text: string; more: boolean } {
  const r = result ?? {};
  const rest: string[] = [];
  if (r.refused?.length) {
    for (const g of r.refused) {
      const objects = g.objects ?? [];
      const shown = objects.slice(0, NAMED);
      const left = g.n - shown.length;
      rest.push(w.refused(g.n, shown.join(', ') + (left > 0 ? ` ${w.more(left)}` : ''), g.code));
    }
  } else if (r.failed) rest.push(w.refusedOld(r.failed));
  if (r.unknown) rest.push(w.unknown(r.unknown));
  if (r.not_sent) rest.push(w.notSent(r.not_sent));
  if (r.not_started) rest.push(w.notStarted(r.not_started));
  if (r.job_error) rest.push(r.job_error);
  const elected = r.elected ?? 0;
  const parts = elected > 0 || rest.length === 0 ? [w.elected(elected), ...rest] : rest;
  return { text: parts.join(' '), more: rest.length > 0 };
}
