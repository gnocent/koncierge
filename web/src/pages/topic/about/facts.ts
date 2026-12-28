// What the drawing and the detail of the Description tab of a topic count from its partitions. Pure.

export interface Load {
  leads: number;
  copies: number;
  /** What is written on the broker through the partitions it leads, msg/s; null: not read. */
  rate: number | null;
  /** `rate` is not a measure of all it writes: some partition it leads is not read, or it is an even share. */
  approx?: boolean;
  /** Its copies out of the ISR. */
  late?: number;
}

export function loads(parts: { id: number; leader: number; replicas: number[]; isr?: number[]; rate?: number }[], brokers: number[]): Map<number, Load> {
  const read = parts.some((p) => p.rate !== undefined);
  const out = new Map<number, Load>(brokers.map((id) => [id, { leads: 0, copies: 0, rate: read ? 0 : null }]));
  const measured = new Map<number, number>();
  for (const p of parts)
    for (const id of p.replicas) {
      const b = out.get(id);
      if (!b) continue;
      if (p.isr && !p.isr.includes(id)) b.late = (b.late ?? 0) + 1;
      if (id !== p.leader) b.copies++;
      else {
        b.leads++;
        if (p.rate === undefined) continue;
        measured.set(id, (measured.get(id) ?? 0) + 1);
        if (b.rate !== null) b.rate += p.rate;
      }
    }
  for (const [id, b] of out) {
    const known = measured.get(id) ?? 0;
    if (known === b.leads) continue;
    if (known) b.approx = true;
    else b.rate = null;
  }
  return out;
}

/** Where no partition tells the rate of a broker (a date looked at), the figure of the flow, marked when it is a share. */
export function filled(held: Map<number, Load>, flow: { name: string; rate: number; even?: boolean; rate_partial?: boolean }[]): Map<number, Load> {
  for (const n of flow) {
    const b = held.get(Number(n.name));
    if (b && b.rate === null && !n.rate_partial) [b.rate, b.approx] = [n.rate, n.even || undefined];
  }
  return held;
}

/** The copies of a partition once the move under way is left aside: the replicas being added do not count yet. */
export const settled = <T extends { replicas: number[]; adding?: number[] }>(p: T): number[] => p.replicas.filter((b) => !p.adding?.includes(b));
