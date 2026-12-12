// The value beside the curve of a group node, in the unit the blocks « Retard en » chose (v25). It says how sure it is:
// « ≈ » for what is estimated, « ≥ » for a floor, « — » with its reason where there is none, never a figure made up.
import type { FlowCurve, FlowNode, GroupUsual } from './api';
import { behindWords } from './flow';
import { bytes, duration, num, rate } from './format';
import { t } from './i18n';
import { lagSeconds, readRef } from './lagtime';
import type { LagUnit } from './lagline';

export interface LagValue {
  text: string;
  tip: string;
  /** « — »: nothing to say in this unit. */
  none?: boolean;
}

/** The mean read rate of the period: the mean of the cells of the curve of the read rate of the node, none where it has no measure. */
export function meanOf(read: FlowCurve | undefined): number | null {
  const v = (read?.cells ?? []).filter((c): c is number => c !== null);
  return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
}

/**
 * `usual` is the usual of the group node (live only): with it, the lag in time is converted at the usual read rate of the group,
 * without it at the mean read rate of the period, that of the cells of its curve of the read rate (`read`, over the period of the band):
 * see lagtime.ts. A reader without that curve, or whose curve adds up only the busiest of its series, has no such rate, and says so.
 * The usual is that of the whole group: a node that reads only a part of it (a zoom on a topic) takes the same part of the usual (`share`). The oldest message not read (`n.behind`) is a quantity of
 * its own, told in the bubble beside the converted lag, never in its place.
 */
export function lagValue(unit: LagUnit, n: FlowNode, usual?: GroupUsual, read?: FlowCurve): LagValue {
  switch (unit) {
    case 'vol':
      if (n.lag_bytes === undefined) return { text: '—', tip: t('flow.lag.tip.noVolume'), none: true };
      return { text: `${n.lag_bytes_partial ? '≥' : '≈'} ${bytes(n.lag_bytes)}`, tip: t(n.lag_bytes_partial ? 'flow.lag.tip.volumePartial' : 'flow.lag.tip.volume') };
    case 'time': {
      const oldest = n.behind ? `\n${t('flow.lag.tip.oldest', { b: behindWords(n.behind) })}` : '';
      // The usual is the group's whole: this node takes the part of it that it reads now. The mean of a curve of the busiest only says nothing of the node.
      const share = usual?.read?.now && usual.read.now > 0 ? Math.min(1, n.rate / usual.read.now) : undefined;
      const ref = readRef({ usual, share, period: read?.partial ? null : meanOf(read) });
      const secs = ref ? lagSeconds(n.lag ?? 0, ref.rate) : null;
      if (!ref || secs === null) return { text: '—', tip: t(read?.partial ? 'flow.lag.tip.partialRate' : 'flow.lag.tip.noTime') + oldest, none: true };
      const text = secs === 0 ? t('flow.upToDate') : t('flow.approx', { d: duration(Math.max(1, secs) * 1000) });
      return { text, tip: t('flow.lag.tip.timeRef', { lag: num(n.lag ?? 0), rate: rate(ref.rate), source: t(ref.source === 'usual' ? 'flow.lag.ref.usual' : 'flow.lag.ref.mean') }) + oldest };
    }
  }
  return { text: num(n.lag ?? 0), tip: t('flow.lag.tip.msg') };
}
