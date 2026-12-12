// The configured clusters (GET /api/v1/clusters), shared by the header
// selector, the home and the cluster screens: those where the person has a role.
import { api, type ClusterSummary } from './api';
import { DISK_WARN } from './limits';
import { router } from './router.svelte';
import { session } from './session.svelte';

class Clusters {
  list = $state<ClusterSummary[]>([]);
  loaded = $state(false);
  error = $state('');

  async load() {
    try {
      this.list = await api.clusters();
      this.error = '';
    } catch (e) {
      this.error = (e as Error).message;
    } finally {
      this.loaded = true;
    }
  }

  byId(id: string): ClusterSummary | undefined {
    return this.list.find((c) => c.id === id);
  }

  /** The role of the person on a cluster; the one of the session while the list is not there. */
  roleOn(id: string) {
    return this.loaded ? this.byId(id)?.role : session.info?.role;
  }

  /**
   * The objective of filling of the disks of a cluster, from 0 to 1. Without an id it is the cluster on screen; on a screen of no
   * cluster (the fleet, the assistant) it is the one that every cluster of the list shares, and only when they do share one: 85 %
   * is the usual objective, not the answer for clusters that have another.
   */
  diskTarget(id?: string): number {
    const on = id ?? router.route.params.cluster;
    const targets = on ? [this.byId(on)] : this.list;
    const set = new Set(targets.map((c) => c?.disk_target || 85));
    return set.size === 1 ? [...set][0] / 100 : DISK_WARN;
  }

  /** The person acts on this cluster, as far as its role goes. */
  operates(id: string) {
    return this.roleOn(id) === 'operator';
  }

  /** The person may ask what the masking rules hide of a topic: an operator, or a reader of a cluster where the messages are open to readers. Asked otherwise it would be a refusal. */
  readsMasking(id: string) {
    return this.operates(id) || !!this.byId(id)?.messages_readers;
  }

  /** The person changes the security of this cluster: its operator, and the cluster has opened the security to changes. */
  changesSecurity(id: string) {
    const c = this.byId(id);
    return this.operates(id) && !!c?.actions && !!c.actions_security;
  }
}

export const clusters = new Clusters();
