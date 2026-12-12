// The plans of the assistant on a topic (?plan=<id>) that the page of the topic opens: the form of the gesture, set on what the plan asks.
// `topic.partitions` opens the slider at the total asked, `topic.purge` and `topic.copy` open their forms filled (the purge up to a group
// on its fourth bound). The caller checks that the plan is for its cluster; the topic is checked here.
import type { ActionBody } from './api';

export type TopicPlanForm = 'partitions' | 'purge' | 'copy';

export interface TopicPlan {
  acting: TopicPlanForm;
  /** The new total of partitions of a `topic.partitions`. */
  total?: number;
  /** The body, for the forms that read it. */
  initial?: ActionBody;
}

/** What the page of `topic` opens for a plan of this kind, or null when the plan is not for this page. */
export function topicPlanAction(kind: string, body: ActionBody, topic: string): TopicPlan | null {
  if (kind === 'topic.partitions' && body.topic === topic && body.partitions) return { acting: 'partitions', total: body.partitions };
  if (kind === 'topic.purge' && body.topic === topic) return { acting: 'purge', initial: body };
  if (kind === 'topic.copy' && body.source === topic) return { acting: 'copy', initial: body };
  return null;
}
