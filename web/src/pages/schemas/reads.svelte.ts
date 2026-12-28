// What the list asks for one subject at a time: the difference of those drawn as cards and of the first one in red, the fields of those
// drawn as sheets. A version never changes, so what was read is kept; what failed is asked again at the next reading of the page.
import { api } from '../../lib/api';
import type { SchemaItem, SchemaVersion } from '../../lib/api/ecosystem';
import type { SchemaDiffOut } from '../../lib/api/schemas';
import { previousVersion } from './board';

class Reads<T> {
  private values = $state.raw<Record<string, T | null>>({});
  private asked = new Set<string>();

  of(key: string): T | null | undefined {
    return this.values[key];
  }

  read(key: string, ask: () => Promise<T>): void {
    if (this.asked.has(key)) return;
    this.asked.add(key);
    const keep = (v: T | null) => (this.values = { ...this.values, [key]: v });
    ask().then(keep, () => {
      this.asked.delete(key);
      keep(null);
    });
  }
}

const keyOf = (cluster: string, it: SchemaItem) => JSON.stringify([cluster, it.subject, previousVersion(it), it.version]);

/** Undefined: not answered yet, or nothing to ask; null: the reading failed. */
export class SubjectReads {
  private diffs = new Reads<SchemaDiffOut>();
  private versions = new Reads<SchemaVersion>();

  diffOf(cluster: string, it: SchemaItem) {
    return this.diffs.of(keyOf(cluster, it));
  }

  readDiff(cluster: string, it: SchemaItem): void {
    const from = previousVersion(it), to = it.version;
    if (from !== undefined && to) this.diffs.read(keyOf(cluster, it), () => api.schemaDiff(cluster, it.subject, from, to));
  }

  versionOf(cluster: string, it: SchemaItem) {
    return this.versions.of(keyOf(cluster, it));
  }

  readVersion(cluster: string, it: SchemaItem): void {
    const v = it.version;
    if (v) this.versions.read(keyOf(cluster, it), () => api.schemaVersion(cluster, it.subject, v));
  }
}
