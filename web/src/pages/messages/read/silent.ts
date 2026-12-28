// The messages that stay in bytes because the Schema Registry did not answer. Pure.
import type { Message } from '../../../lib/api/messages';

export function silentOf(items: Message[]): { n: number; ids: number[] } {
  const silent = items.filter((m) => m.value.undecoded_why === 'registry');
  const ids = new Set(silent.map((m) => m.schema_id).filter((id): id is number => id !== undefined));
  return { n: silent.length, ids: [...ids].sort((a, b) => a - b) };
}
