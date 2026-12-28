// What each condition of a rule reads on one object, and whether it holds. A relative main condition is a change in percent: it is
// compared with the change, never with the raw value.
export interface Cond { metric: string; op: '<' | '<=' | '>' | '>='; value: number; unit: string }
export type Held = Cond & { reading?: number; relative: boolean; change?: number; held?: boolean };

const holds = (op: Cond['op'], v: number, limit: number) => (op === '<' ? v < limit : op === '<=' ? v <= limit : op === '>' ? v > limit : v >= limit);

export function conditions(rule: Cond & { vs?: string; and?: Cond[] }, o: { reading?: number; change?: number; added?: number[] }): Held[] {
  const one = (c: Cond, reading: number | undefined, relative: boolean): Held => {
    const v = relative ? o.change : reading;
    return { metric: c.metric, op: c.op, value: c.value, unit: c.unit, reading, relative, ...(relative ? { change: o.change } : {}), ...(v === undefined ? {} : { held: holds(c.op, v, c.value) }) };
  };
  return [one(rule, o.reading, !!rule.vs), ...(rule.and ?? []).map((c, i) => one(c, o.added?.[i], false))];
}
