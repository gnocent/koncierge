// The thresholds of alerts.rules that a cluster follows, asked of the server once and kept: they
// come from the configuration file, which is read at start. The curves ask through here.
import { api, type ClusterRule } from './api';
import { rulesFor, type CurveSubject, type RuleLine } from './ruleLines';

const NONE: ClusterRule[] = [];
const asked = new Set<string>();
// The replay of the rules is made in the background: a rule that says `pending` is asked again a few times.
const AGAIN_MS = 4000;
const AGAIN_MAX = 8;
let byCluster = $state.raw<Record<string, ClusterRule[]>>({});

/** The rules of a cluster: none until the server has answered, and when it cannot. */
export function clusterRules(cluster: string): ClusterRule[] {
  if (!asked.has(cluster)) {
    asked.add(cluster);
    ask(cluster, 0);
  }
  return byCluster[cluster] ?? NONE;
}

function ask(cluster: string, again: number) {
  api
    .rules(cluster)
    .then((items) => {
      // A rule that is off in the environment of the cluster draws no line.
      byCluster = { ...byCluster, [cluster]: items.filter((r) => r.active !== false) };
      if (again < AGAIN_MAX && items.some((r) => r.replay?.state === 'pending')) setTimeout(() => ask(cluster, again + 1), AGAIN_MS);
    })
    .catch(() => asked.delete(cluster)); // asked again the next time a curve is drawn
}

/** The lines to draw on a curve of a cluster. */
export const ruleLines = (cluster: string, s: CurveSubject): RuleLine[] => rulesFor(clusterRules(cluster), s);
