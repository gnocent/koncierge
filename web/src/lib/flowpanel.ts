// What the panel of a node of the flow says: its three figures, by what the node is.
import type { Flow, FlowNode } from './api';
import { rateWords, type PanelCurve } from './flow';
import { bytes, dateTime, duration, num } from './format';
import { t, tn } from './i18n';
import { curveKeys, curveOf, lagKind, type CurveKey } from './lagline';
import { meanOf, nodeVolume } from './volume';

/** The three figures at the head of the panel of a node: what it says of itself, by what it is. */
export function panelFigures(n: FlowNode, live: boolean): { key: string; label: string; value: string }[] {
  const f = (key: string, label: string, value: string) => ({ key, label, value });
  const produced = f('produced', t('flow.panel.produced'), rateWords(n.rate));
  const read = (v: number | undefined) => f('read', t('flow.panel.read'), rateWords(v ?? 0));
  const lag = f('lag', t('flow.panel.lag'), n.lag_unknown ? '?' : t('flow.panel.msgs', { n: num(n.lag ?? 0) }));
  if (n.kind === 'producers') return [produced, f('producers', t('flow.panel.producers'), n.uncounted ? '—' : num(n.count))];
  if (n.kind === 'rack' || n.kind === 'broker' || n.id === 'others:brokers') return [produced, read(n.read), f('replication', t('flow.panel.replication'), rateWords(n.replication ?? 0))];
  if (n.kind === 'partition' || n.id === 'others:partitions') return [produced, read(n.read), lag];
  if (n.kind === 'member' || n.id === 'others:members') return [read(n.rate), lag, f('partitions', t('flow.panel.partitions'), num(n.partitions ?? 0))];
  if (n.kind === 'group' || n.kind === 'group_family' || n.id === 'others:groups') return [lag, read(n.rate), f('members', t('flow.panel.members'), num(n.members ?? 0))];
  const volume = nodeVolume(n, 'topic', live);
  return [produced, f('volume', t('flow.panel.volume'), volume?.text ?? '—'), f('readers', t('flow.panel.readers'), num(n.readers))];
}

/**
 * What the panel of a topic says of its last write and of the size of a message, nothing read of the messages: the last time the end of
 * a partition was seen to rise, and the mean size from the collection. Four cases: unknown at a date in the past (the strip shows what was
 * written then), never written (every end at 0), older than the data kept (at least since), and a date, never told to the second (the
 * precision is 15 s over the last 3 hours, 5 minutes beyond). Absent for a node that is not a topic, or when nothing is known.
 */
export function writeLine(n: FlowNode, live: boolean, now: number): { text: string; help: string } | null {
  if (n.kind !== 'topic') return null;
  const help = t('flow.panel.write.help');
  if (!live) return { text: t('flow.panel.write.past'), help };
  let when = '';
  if (n.never_written) when = t('flow.panel.write.never');
  else if (n.last_write !== undefined && n.last_write_open) when = t('flow.panel.write.before', { date: dateTime(n.last_write) });
  else if (n.last_write !== undefined) {
    const ago = Math.max(0, now - n.last_write);
    when = t('flow.panel.write.at', { ago: ago < 60_000 ? t('flow.panel.write.lessThanAMinute') : t('group.ago', { d: duration(ago) }) });
  }
  const size = n.mean_size !== undefined ? t('flow.panel.write.size', { size: bytes(n.mean_size) }) : '';
  const text = [when, size].filter(Boolean).join(' · ');
  return text ? { text, help } : null;
}

/** The size of the messages that a curve of a node counts, `bytesFloor` when some of them have none that is known. The bytes of a node are those
 *  of what is produced, or of what is read on the side of the consumer groups; a broker and a rack have both in their load. */
export function curveBytes(flow: Flow, key: CurveKey, n: FlowNode): Pick<PanelCurve, 'msgBytes' | 'bytesFloor'> {
  if (key === 'lag') return {};
  if (n.kind === 'broker' || n.kind === 'rack') {
    let messages = 0, sum = 0, short = false;
    for (const b of flow.broker_load ?? []) {
      if (n.kind === 'broker' ? `b:${b.id}` !== n.id : b.rack !== n.name) continue;
      messages += key === 'read' ? b.read : b.rate;
      sum += (key === 'read' ? b.read_bytes_rate : b.bytes_rate) ?? 0;
      short ||= !!(key === 'read' ? b.read_bytes_partial : b.bytes_partial);
    }
    return messages && sum ? { msgBytes: sum / messages, bytesFloor: short } : {};
  }
  return { msgBytes: n.mean_size ?? (key !== 'read' || ['group', 'group_family', 'member'].includes(n.kind) ? meanOf(n) : undefined) };
}

/** The curves of the panel of a node: the lag when it tells one, then what it produces or reads. */
export function panelCurves(flow: Flow, n: FlowNode): PanelCurve[] {
  const naWords = (na: 'capped' | 'old') => t(na === 'old' ? 'flow.curve.old' : 'flow.curve.capped');
  const curveFmt = (key: CurveKey) => (key === 'lag' ? (v: number) => tn('flow.lag', Math.round(v)) : rateWords);
  const out: PanelCurve[] = [];
  const keys: CurveKey[] = [...(lagKind(flow, n) === 'curve' ? (['lag'] as const) : []), ...curveKeys(n)];
  for (const key of keys) {
    const c = curveOf(flow, key, n);
    if (!c) continue;
    const curve: PanelCurve = { key, cells: c.cells ?? [], from: flow.series_from ?? 0, step: flow.series_step ?? 1, na: c.na ? naWords(c.na) : undefined, partial: c.partial, fmt: curveFmt(key), ...curveBytes(flow, key, n) };
    // A group (or a family of groups) draws what its topics produce against what it reads, when the server read it.
    const intake = key === 'read' && !c.na ? flow.intake_series?.[n.id] : undefined;
    if (intake?.cells) [curve.intake, curve.intakeBytes] = [intake.cells, n.mean_size ?? null];
    else if (intake?.na) curve.intakeNa = t('flow.panel.intake.capped');
    out.push(curve);
  }
  return out;
}
