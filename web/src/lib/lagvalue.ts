// The value beside the curve of a group node, in the unit the blocks « Retard en » chose (v25). It says how sure it is:
// « ≈ » for a volume that is estimated, « ≥ » for a floor, « plus de » for an age only known to be over it, « — » with its reason where there is none, never a figure made up.
import type { FlowNode } from './api';
import { behindWords } from './flow';
import { bytes, duration, num } from './format';
import { t } from './i18n';
import type { LagUnit } from './lagline';

export interface LagValue {
  text: string;
  tip: string;
  /** « — »: nothing to say in this unit. */
  none?: boolean;
}

/**
 * The lag in time is the age of the oldest unread message, as the server serves it on the node (`behind`, else `delay`, in
 * seconds); it is never the lag over a rate. Without it the age is not known, which is not "up to date" unless nothing waits.
 */
export function lagValue(unit: LagUnit, n: FlowNode): LagValue {
  switch (unit) {
    case 'vol':
      if (n.lag_bytes === undefined) return { text: '—', tip: t('flow.lag.tip.noVolume'), none: true };
      return { text: `${n.lag_bytes_partial ? '≥' : '≈'} ${bytes(n.lag_bytes)}`, tip: t(n.lag_bytes_partial ? 'flow.lag.tip.volumePartial' : 'flow.lag.tip.volume') };
    case 'time': {
      const tip = n.behind ? t('flow.lag.tip.oldest', { b: behindWords(n.behind) }) : t('flow.lag.tip.age');
      const ms = n.behind ? (n.behind.age ?? n.behind.hi ?? n.behind.lo) : n.delay === undefined ? undefined : n.delay * 1000;
      if (ms === undefined) return n.lag === 0 ? { text: t('flow.upToDate'), tip: t('flow.lag.tip.msg') } : { text: '—', tip: t('flow.lag.tip.noAge'), none: true };
      if (n.behind?.open) return { text: behindWords(n.behind), tip };
      return { text: ms === 0 ? t('flow.upToDate') : duration(Math.max(1000, ms)), tip };
    }
  }
  return { text: num(n.lag ?? 0), tip: t('flow.lag.tip.msg') };
}
