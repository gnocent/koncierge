// The words the views of the list of the connectors share.
import type { ConnectorItem } from '../../lib/api/ecosystem';
import { t } from '../../lib/i18n';

/** From this a lag is written short. */
export const BIG = 10_000;

/** The key of a connector among those of every Connect cluster. */
export const rowKey = (c: { connect: string; name: string }) => `${c.connect}/${c.name}`;

/** The state of a connector in a word: a failed task makes it failed. */
export function stateWord(c: ConnectorItem): string {
  if (c.health === 'FAILED') return t('clist.state.failed');
  if (c.state === 'STOPPED') return t('clist.state.stopped');
  if (c.state === 'PAUSED' || c.health === 'PAUSED') return t('clist.state.paused');
  if (c.state === 'RUNNING' && !c.tasks.length) return t('csheet.top.noTask');
  if (c.health === 'RUNNING') return t('clist.state.running');
  const odd = c.tasks.find((k) => k.state !== 'RUNNING')?.state ?? c.state;
  if (odd === 'UNASSIGNED') return t('clist.state.unassigned');
  return odd === 'RESTARTING' ? t('clist.state.restarting') : odd;
}
