// The words of a flow card, pure: the texts come through `Tr`, the figures through `fmt` (a value with its unit).
import type { Chart } from './chart';

export type Tr = {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
};

/** How many topics a flow holds: its bands and the topics outside them. */
export const flowTopics = (c: Chart, tr: Tr): string => tr.tn('chart.flow.topics', (c.items?.length ?? 0) + (c.others ?? 0));

/** A flow said in words: each topic and its value, the rest of the topics, then the total. */
export function flowDescribe(c: Chart, tr: Tr, fmt: (v: number) => string): string {
  const items = c.items ?? [];
  const parts = items.map((i) => `${i.label} ${fmt(i.value)}`);
  const more = c.others ?? 0;
  const total = c.total ?? 0;
  if (more > 0) parts.push(`${tr.tn('chart.flow.others', more)} ${fmt(Math.max(total - items.reduce((s, i) => s + i.value, 0), 0))}`);
  if (total > 0) parts.push(tr.t('chart.flow.total', { value: fmt(total) }));
  return parts.join(', ');
}
