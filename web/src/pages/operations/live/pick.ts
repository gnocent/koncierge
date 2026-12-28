// The line of In progress that the column describes: the one of the address when it is still there, else the unit that runs, else the
// next one to stop, else a broker away. Pure.
import type { OperationsLive } from '../../../lib/api/operations';
import { parseLu, type Lu } from '../address.ts';
import { awaySeen } from './top.ts';

export function pick(live: OperationsLive, said: string | null): Lu | undefined {
  const lu = parseLu(said);
  const units = live.operation?.defs ?? [];
  if (lu?.kind === 'unit' && units.some((d) => d.id === lu.name)) return lu;
  if (lu?.kind === 'broker' && awaySeen(live).some((r) => r.broker === lu.id)) return lu;
  if (lu?.kind === 'job' && live.work?.some((w) => w.job === lu.id)) return lu;
  const out = awaySeen(live)[0];
  if (live.operation?.state === 'active') {
    const state = new Map((live.operation.units ?? []).map((u) => [u.unit, u.state]));
    const of = (s: string) => units.find((d) => (state.get(d.id) ?? 'pending') === s);
    const d = of('down') ?? of('catching_up') ?? of('pending') ?? units[0];
    if (d) return { kind: 'unit', name: d.id };
  }
  if (out) return { kind: 'broker', id: out.broker };
  const job = live.work?.find((w) => w.job !== undefined)?.job;
  return job === undefined ? undefined : { kind: 'job', id: job };
}
