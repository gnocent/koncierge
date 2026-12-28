// The file of the rules: one line a rule, with every column of what the API serves and what it would have done over the history kept.
import type { ClusterEventRule, ClusterRule } from '../../../lib/api';
import { snapshotJob, type Format, type Job } from '../../../lib/export';
import { ruleRows } from './exportRows';

export const exportRules = (cluster: string, items: (ClusterRule | ClusterEventRule)[]) => (as: Format, when: number): Job =>
  snapshotJob({ cluster, view: 'rules', at: when, filters: {}, format: as === 'csv' ? 'csv' : 'json', items: () => ruleRows(items) });
