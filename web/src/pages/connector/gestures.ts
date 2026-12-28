// The gestures that a cause points at, in the order served: each leads somewhere, or says why it does not. Pure: the words and the
// addresses are given, no Svelte, no DOM.
import type { ConnectGesture } from '../../lib/api/ecosystem';
import type { t } from '../../lib/i18n';

export interface GestureInput {
  gestures: ConnectGesture[];
  /** The task at fault, -1: the connector itself. */
  task: number;
  /** A sink: the partitions the task holds, with the position of its consumer group. */
  held: { topic: string; partition: number; position: number }[];
  topics: string[];
  /** Why nothing is written from here; absent when the reader may. */
  shut?: string;
  /** The reader may read the messages of this cluster. */
  reads: boolean;
  href: (path: string, query?: Record<string, string>) => string;
  words: { t: typeof t };
}

export interface Gesture {
  testid: string;
  text: string;
  href?: string;
  run?: 'restart' | 'config';
  shut?: string;
}

/** A message that blocks is looked for on a few partitions, a topic among a few. */
const MOST = 3;

export function gesturesOf({ gestures, task, held, topics, shut, reads, href, words: { t } }: GestureInput): Gesture[] {
  const write = (g: Gesture, run: Gesture['run']): Gesture => (shut ? { ...g, shut } : { ...g, run });
  return gestures.flatMap((g): Gesture[] => {
    switch (g) {
      case 'restart_task':
        return [write({ testid: 'cause-restart', text: task < 0 ? t('connect.act.restart') : t('connect.gesture.restart_task', { id: task }) }, 'restart')];
      case 'edit_config':
        return [write({ testid: 'cause-config', text: t('connect.gesture.edit_config') }, 'config')];
      case 'read_message': {
        const text = t('connect.gesture.read_message');
        if (!reads) return [{ testid: 'cause-read', text, shut: t('connect.gesture.readShut') }];
        if (!held.length) return [{ testid: 'cause-read', text, shut: t('connect.gesture.noPosition') }];
        return held.slice(0, MOST).map((p) => ({
          testid: 'cause-read',
          text: `${text}, ${t('connect.causes.partition', { n: p.partition })}`,
          href: href('/messages', { topic: p.topic, partition: String(p.partition), around: String(p.position) }),
        }));
      }
      case 'open_acls':
        return [{ testid: 'cause-acls', text: t('connect.gesture.open_acls'), href: href('/security') }];
      case 'open_topic': {
        const text = t('connect.gesture.open_topic');
        if (!topics.length) return [{ testid: 'cause-topic', text, shut: t('connect.gesture.noTopic') }];
        return topics.slice(0, MOST).map((name) => ({ testid: 'cause-topic', text: `${text} ${name}`, href: href(`/t/${encodeURIComponent(name)}`) }));
      }
      default:
        return [{ testid: 'cause-other', text: t('connect.gesture.other', { gesture: g }) }];
    }
  });
}
