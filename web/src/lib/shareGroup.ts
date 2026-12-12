// What the page says of the type of a group (v17): the four types of Kafka 4, and why the lag of a share group was not read.
import type { GroupType } from './api';
import { t } from './i18n';

/** The types of a group, in the order of the blocks. Technical names: never translated. */
export const GROUP_TYPES: GroupType[] = ['classic', 'consumer', 'share', 'streams'];

/**
 * Why the lag of a share group was not read, in words. The server gives the cause as the broker's own text; the ones that
 * Koncierge knows are said plainly, any other is shown as it came.
 */
export function lagCause(cause: string): string {
  if (cause.startsWith('GROUP_AUTHORIZATION_FAILED')) return t('group.share.cause.denied');
  if (cause.includes('is not supported by the broker')) return t('group.share.cause.unsupported');
  if (cause.includes('gives no lag for the partition')) return t('group.share.cause.noState');
  return cause;
}
