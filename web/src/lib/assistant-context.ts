// The object the person is looking at, for the assistant panel: pure, it reads a route only.
import type { Route } from './routes.ts';

export type AssistantContext = { type: 'cluster' | 'broker' | 'topic' | 'group' | 'rack' | 'machine'; name: string; cluster: string };

// The screens of an object: the home of a cluster, a broker, a topic, a consumer group (alone or crossed with a topic), a rack, a machine.
const objects: Record<string, [AssistantContext['type'], string]> = {
  cluster: ['cluster', 'cluster'],
  broker: ['broker', 'broker'],
  topic: ['topic', 'topic'],
  group: ['group', 'group'],
  rack: ['rack', 'rack'],
  machine: ['machine', 'machine'],
};

export function assistantContext(route: Route): AssistantContext | null {
  const o = objects[route.name];
  const cluster = route.params.cluster;
  const name = o ? route.params[o[1]] : undefined;
  if (!o || !cluster || !name) return null;
  return { type: o[0], name, cluster };
}
