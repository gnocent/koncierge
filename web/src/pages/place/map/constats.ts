// The texts to copy of the problems, kept for their chronicle. One is made again when what it names, the cluster or the date
// changes, and it reads the problem as it is when copied, not as it was at the first gesture. Pure: `npm run test:unit`.

export function keptConstats<I extends { id: string; total?: number; since?: number; items?: { name: string }[] }, C>(make: (now: () => I, it: I) => C) {
  const kept = new Map<string, { list: () => I[]; value: C }>();
  return (where: [cluster: string, date: number], it: I, list: () => I[]): C => {
    const key = JSON.stringify([...where, it.id, it.total, it.since, it.items?.map((o) => o.name)]);
    let k = kept.get(key);
    if (!k) {
      let last = it;
      const held = { list, value: undefined as C };
      held.value = make(() => (last = held.list().find((x) => x.id === it.id) ?? last), it);
      kept.set(key, (k = held));
    }
    k.list = list;
    return k.value;
  };
}
