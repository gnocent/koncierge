// What is said of a consumer group that reads here, the same in its box and in the column on the right. A figure that is not known is a
// dash, never « à jour » and never 0.
import type { BrokerFlow, FlowGroup } from '../../../lib/api/brokerFlow';
import { bytes, fullRate } from '../../../lib/format.ts';
import { t } from '../../../lib/i18n';
import { ageSaid } from './floor';

export const lateOf = (g: FlowGroup): boolean => !!g.late || g.verdict === 'stopped';

export function behindSaid(g: FlowGroup, duration: (ms: number) => string): string {
  if (g.verdict === 'stopped') return t('bdesc.side.stopped');
  if (g.late) return ageSaid(g.behind, duration);
  // The server leaves `late` out when false: without a delay measured nor a verdict that says so, nothing is said.
  return g.behind || g.verdict === 'healthy' || g.verdict === 'idle' ? t('bdesc.side.upToDate') : '—';
}

export function rateSaid(g: FlowGroup, flow: Pick<BrokerFlow, 'read_unknown'>): string {
  if (g.bytes !== undefined) return `${g.partial ? '≥ ' : ''}${bytes(g.bytes)}/s`;
  if (g.messages !== undefined) return `${g.partial ? '≥ ' : ''}${t('bdesc.draw.msgs', { rate: fullRate(g.messages) })}`;
  return flow.read_unknown ? t('bdesc.side.otherRack') : '—';
}

/** Where the copy read is not known, the sentence stands by itself. */
export const readSaid = (g: FlowGroup, flow: Pick<BrokerFlow, 'read_unknown'>): string =>
  flow.read_unknown && g.bytes === undefined && g.messages === undefined ? t('bdesc.side.otherRack') : t('bdesc.side.reads', { rate: rateSaid(g, flow) });
