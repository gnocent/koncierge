import type { ClusterMap, MapBroker } from './api';

/** Every broker of a map, with its rack and machine. */
export function eachBroker(map: ClusterMap, f: (b: MapBroker, machine: string, rack: string) => void) {
  for (const rack of map.racks) for (const m of rack.machines) for (const b of m.brokers) f(b, m.name, rack.name);
}
