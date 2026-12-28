type Held = { replicas: number[]; isr: number[]; adding?: number[] | null };

/** The replicas in the ISR out of those the partition has to keep: one being added is not a missing copy, as in the server. */
export function copies(p: Held): { isr: number; of: number } {
  const kept = p.replicas.filter((b) => !p.adding?.includes(b));
  return { isr: kept.filter((b) => p.isr.includes(b)).length, of: kept.length };
}

/** A copy the partition has to keep is out of the ISR. */
export function underReplicated(p: Held): boolean {
  const c = copies(p);
  return c.isr < c.of;
}
