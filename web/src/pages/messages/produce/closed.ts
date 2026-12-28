// Producing that is closed: where else it could be done. Never production, never a cluster that does not say what it is. Pure.
import type { ClusterSummary } from '../../../lib/api/home';

const TRIAL = ['preproduction', 'qualification', 'integration', 'development'];
const MOST = 3;

export const openElsewhere = (all: ClusterSummary[], here: string, operates: (id: string) => boolean): ClusterSummary[] =>
  all.filter((c) => c.id !== here && TRIAL.includes(c.environment) && !!c.actions && !!c.actions_produce && operates(c.id)).slice(0, MOST);
