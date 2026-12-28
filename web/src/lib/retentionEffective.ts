// What the effective retention of a topic says, in words. The server computes the verdicts (a block `retention` of the
// detail of a topic); here they are only written, in the language of the person.
import type { EffectiveRetention, RetentionVerdict } from './api';
import { configDuration } from './configReadable';
import { bytes, num, written } from './format';
import { tk } from './i18n';

const DAY = 86_400_000;
const percent = (f: number) => `${num(Math.round(f * 100))} %`;
const approx = (ms: number) => `≈ ${configDuration(ms)}`;
// When the time decides, the duration is the setting: Kafka erases whole segments, so a message stays at least that long.
const keptText = (by: string, ms: number) => (by === 'time' ? tk('reteff.atLeast', { value: configDuration(ms) }) : approx(ms));
const of = (r: EffectiveRetention, v: RetentionVerdict) => r.partitions.filter((p) => p.verdict === v);
/** The limits as set, in words: « 7 j, 50 GiB par partition », or the absence of both. */
export function setText(r: EffectiveRetention): string {
  const parts: string[] = [];
  if (r.set_ms > 0) parts.push(configDuration(r.set_ms));
  if (r.set_bytes > 0) parts.push(`${bytes(r.set_bytes)} ${tk('config.perPartition')}`);
  return parts.join(', ') || tk('reteff.noLimit');
}

/** The calculation behind a duration limited by size, written out: « 50 GiB ÷ ≈ 20 GiB écrits par jour et par partition = 2 j 12 h ». */
export function calculation(r: EffectiveRetention): string {
  const sized = of(r, 'size').filter((p) => p.write_bytes !== undefined && p.kept_ms !== undefined).sort((a, b) => a.kept_ms! - b.kept_ms!);
  const p = sized[Math.floor(sized.length / 2)];
  if (!p || r.set_bytes <= 0) return '';
  return tk('reteff.calc', { limit: bytes(r.set_bytes), perDay: bytes(p.write_bytes! * (DAY / 1000)), kept: configDuration(p.kept_ms!) });
}

/** The proposal that keeps the time that is set: the limit, what it adds on disk, the write of the busiest partition each day. */
export function proposal(r: EffectiveRetention): { limit: number; extra: number; perDay: number; text: string } | null {
  if (!r.proposal || r.set_ms <= 0) return null;
  const perDay = r.proposal.retention_bytes / (r.set_ms / DAY);
  return {
    limit: r.proposal.retention_bytes,
    extra: r.proposal.extra_bytes,
    perDay,
    text: tk('reteff.proposal.text', { set: configDuration(r.set_ms), limit: bytes(r.proposal.retention_bytes), perDay: bytes(perDay), extra: bytes(r.proposal.extra_bytes) }),
  };
}

/** A count, short, with the sign that it is approximate: ≈ 436 M, ≈ 1,84 M, ≈ 9 800. */
export function approxCount(n: number): string {
  const f = (v: number, unit: string) => `≈ ${written(v, v < 10 ? 2 : v < 100 ? 1 : 0)} ${unit}`;
  if (n >= 1e9) return f(n / 1e9, tk('reteff.unit.billion'));
  if (n >= 1e6) return f(n / 1e6, 'M');
  return `≈ ${num(n)}`;
}

const POLICIES: Record<string, string> = { delete: 'reteff.policy.delete', compact: 'reteff.policy.compact', 'compact,delete': 'reteff.policy.both', 'delete,compact': 'reteff.policy.both' };

/** The figure of the retention in the header of a topic, and the line under it. */
export function headline(r: EffectiveRetention | undefined, policy: string | undefined): { value: string; label: string; bad?: boolean } {
  const word = policy === undefined ? tk('reteff.policy.unknown') : POLICIES[policy] ? tk(POLICIES[policy]) : policy;
  if (!r) return { value: '—', label: tk('reteff.head.label', { policy: word, set: '' }) };
  const set = setText(r);
  switch (r.verdict) {
    case 'compacted':
      return { value: tk('reteff.verdict.compacted'), label: tk('reteff.head.compacted') };
    case 'unlimited':
      return { value: tk('reteff.verdict.unlimited'), label: tk('reteff.head.unlimited'), bad: true };
    case 'size':
    case 'time':
    case 'size_soon':
      return { value: r.median_ms !== undefined ? tk('reteff.real', { value: keptText(r.verdict, r.median_ms) }) : set, label: tk('reteff.head.label', { policy: word, set: tk('reteff.setSuffix', { set }) }) };
    case 'not_yet':
      return { value: tk('reteff.nothingDeleted'), label: tk('reteff.head.label', { policy: word, set: tk('reteff.setSuffix', { set }) }) };
    default:
      return { value: set, label: tk('reteff.head.label', { policy: word, set: '' }) };
  }
}

/** What one copy of the topic weighs: the biggest replica of each partition added up; the sum of the replicas over their number when the partitions are not given. */
export function oneCopy(r: EffectiveRetention | undefined, onDisk: number | undefined, replication: number): number | undefined {
  const sizes = r?.partitions.filter((p) => p.size >= 0 && p.reason !== 'no_size') ?? [];
  if (sizes.length && r && sizes.length === r.partitions.length) return sizes.reduce((a, p) => a + p.size, 0);
  return onDisk !== undefined && replication > 0 ? Math.round(onDisk / replication) : undefined;
}

type ListRetentionRow = { retention_by?: RetentionVerdict; retention_set_ms?: number; retention_kept_ms?: number };

/** « 7 j réglés → »: the time that is set, in front of what the topic really keeps; empty when there is none. */
const setHead = (r: ListRetentionRow): string => (r.retention_set_ms !== undefined ? `${tk('reteff.list.set', { set: configDuration(r.retention_set_ms) })} → ` : '');

/** The retention of a row of the list: the time set, how long a message really stays, and what decides. */
export function listRetention(r: ListRetentionRow): string {
  if (!r.retention_by || r.retention_by === 'unknown') return '—';
  const head = setHead(r);
  // A duration that the server did not give is not written as a dangling « · taille »: the verdict alone is.
  const kept = r.retention_kept_ms !== undefined ? keptText(r.retention_by, r.retention_kept_ms) : '';
  if (!kept && (r.retention_by === 'size' || r.retention_by === 'time' || r.retention_by === 'size_soon')) return tk(`reteff.verdict.${r.retention_by}`);
  return tk(`reteff.list.${r.retention_by}`, { head, kept }).trim();
}

/** The same in the bubble of a block: « 7 j réglés → ≈ 2 j 12 h réels (taille) ». */
export function bubbleRetention(r: ListRetentionRow): string {
  if (!r.retention_by || r.retention_by === 'unknown') return '—';
  const head = setHead(r);
  const kept = r.retention_kept_ms !== undefined ? keptText(r.retention_by, r.retention_kept_ms) : '';
  if (!kept && (r.retention_by === 'size' || r.retention_by === 'time' || r.retention_by === 'size_soon')) return tk(`reteff.verdict.${r.retention_by}`);
  return tk(`reteff.bubble.${r.retention_by}`, { head, kept }).trim();
}

/** The fill of the fullest partition of a row, in percent (the bar is drawn to 100 % at most). */
export const listFill = (r: { retention_fill?: number }): string => (r.retention_fill === undefined ? '' : percent(r.retention_fill));

/** The highest fill, in the bubble of a block: « 101 % au plus ». */
export const bubbleFill = (r: { retention_fill?: number }): string => (r.retention_fill === undefined ? '' : tk('reteff.bubble.fill', { pct: percent(r.retention_fill) }));

/** How near the mean size of a message is to max.message.bytes, in percent. */
export const nearMaxPercent = (r: { mean_size?: number; max_message_bytes?: number }): number | undefined =>
  r.mean_size !== undefined && r.max_message_bytes ? Math.round((r.mean_size / r.max_message_bytes) * 100) : undefined;
