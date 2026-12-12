// The readable form of a value of configuration that is being typed and not sent yet (the editor). The server computes the one of every value
// Kafka has or that a preview carries (`readable`, internal/clusters/configvalue.go); this one reads the same families of settings the same way, and
// the two play one file of cases (internal/clusters/testdata/readable_cases.json, web/e2e/config-readable.spec.ts) so that they do not drift apart.
// It says nothing of a list, a bool, an enum or a text: only the server reads those.
import type { Readable } from './api';

const LONG_MAX = 9223372036854775807n;
const LONG_MIN = -9223372036854775808n;
/** flush.* : the largest number is « never forced », not « no limit ». */
const NEVER_FORCED = new Set(['flush.ms', 'flush.messages']);

/** The kind of the unit that the name of a key tells, and its factor to the base unit (milliseconds, bytes). */
function unitOf(key: string): { kind: 'duration' | 'bytes' | 'count'; factor: number } | null {
  if (key.endsWith('.ms')) return { kind: 'duration', factor: 1 };
  if (key.endsWith('.seconds') || key.endsWith('.sec')) return { kind: 'duration', factor: 1000 };
  if (key.endsWith('.minutes')) return { kind: 'duration', factor: 60_000 };
  if (key.endsWith('.hours')) return { kind: 'duration', factor: 3_600_000 };
  if (key.endsWith('.bytes')) return { kind: 'bytes', factor: 1 };
  if (key === 'flush.messages') return { kind: 'count', factor: 1 };
  return null;
}

/**
 * What a raw value reads as, for a key whose unit its name tells (`.ms`, `.bytes`, `.ratio`...) or whose type (`INT`, `LONG`, `SHORT`, as the
 * configuration of the topic gives it) says a count; undefined for what the server alone reads, and for a text that is not a number.
 */
export function rawReadable(key: string, raw: string, type = ''): Readable | undefined {
  const v = raw.trim();
  if (key.endsWith('.ratio')) {
    return /^[-+]?\d+(\.\d+)?$/.test(v) ? { kind: 'ratio', value: Number(v) * 100 } : undefined;
  }
  let unit = unitOf(key);
  if (!unit) {
    if (!['INT', 'LONG', 'SHORT'].includes(type)) return undefined;
    unit = { kind: 'count', factor: 1 };
  }
  if (!/^[-+]?\d+$/.test(v)) return undefined;
  const n = BigInt(v);
  if (n > LONG_MAX || n < LONG_MIN) return undefined;
  if (n === LONG_MAX) return { kind: unit.kind, code: NEVER_FORCED.has(key) ? 'never_forced' : 'unlimited' };
  if (n === -2n && key.startsWith('local.retention.')) return { kind: unit.kind, code: 'same_as_retention' };
  if (n === -1n && key.startsWith('remote.copy.lag.')) return { kind: unit.kind, code: 'derived' };
  if (n === -1n && unit.kind !== 'count') return { kind: unit.kind, code: 'unlimited' };
  return { kind: unit.kind, value: Number(n) * unit.factor };
}
