// The rows of the export: the clusters shown, as their rows say them. What is not read stays null, never 0.
import type { FleetBlock, FleetItem } from '../../lib/api/home';
import { clusterLevel } from '../../lib/level.ts';
import { topicsOf } from '../../lib/technical.ts';

export function exportRows(items: FleetItem[], blocks: Record<string, FleetBlock | undefined>) {
  return items.map((c) => {
    const s = blocks[c.id]?.summary ?? c.summary;
    const never = c.state === 'never';
    const unread = never || c.state === 'reading'; // its first reading is under way: its counts are not known yet
    const topology = blocks[c.id]?.topology;
    const read = c.state === 'ok' ? (c.last_contact ?? c.memo_at) : (c.summary_at ?? c.last_contact);
    return {
      id: c.id,
      name: c.name,
      environment: c.environment || null,
      state: c.state,
      level: clusterLevel(c).niveau,
      severe: c.counts.severe,
      warn: c.counts.warn,
      upcoming: c.counts.upcoming,
      info: c.counts.info,
      brokers: unread ? null : c.totals.brokers,
      racks: topology?.racks.length ?? null,
      topics: unread ? null : (c.logical ? topicsOf(c.logical.topics, c.logical.technical).n : c.totals.topics),
      partitions: unread ? null : (c.logical?.partitions ?? c.totals.partitions),
      groups: unread ? null : c.totals.groups,
      produced_per_s: s.produce ?? null,
      read_per_s: s.read ?? null,
      disk_used_bytes: s.storage?.total ? s.storage.used : null,
      disk_total_bytes: s.storage?.total || null,
      version: s.kafka?.join(', ') ?? null,
      metadata_version: s.version ?? null,
      read_at: never || !read ? null : new Date(read).toISOString(),
    };
  });
}
