// The last three readings of a topic, kept in the memory of this tab: the request, the page it answered, and the masking of the topic at that
// time. Going back to one reads nothing from the cluster. Nothing is written anywhere (not the session storage, not the server): a message is the
// business data of a team, and a quarter of a gigabyte of them would not belong in a browser store. Forgotten at the logout.
import type { MessagePage } from '../api';
import type { ReadRequest } from './reader.svelte';

/** A page weighs at most 8 MiB of messages: three of them, and the one on screen, is what the tab holds. */
export const KEPT = 3;

export interface KeptRead {
  /** The moment of the reading (ms): it names the reading. */
  at: number;
  /** Where it was made: the tab holds three readings in all, whatever their topic. */
  cluster: string;
  topic: string;
  request: ReadRequest;
  page: MessagePage;
  /** The masking of the topic when it was read, as the API says it: a reading is not brought back under other rules. */
  masking: string;
}

class LastReads {
  private all = $state.raw<KeptRead[]>([]);
  private wanted: KeptRead | undefined;

  /** A reading picked away from the reader (the tab of the saved readings): the reader takes it back once it is there. */
  want(r: KeptRead) {
    this.wanted = r;
  }

  take(cluster: string, topic: string): KeptRead | undefined {
    const r = this.wanted;
    this.wanted = undefined;
    return r && r.cluster === cluster && r.topic === topic ? r : undefined;
  }

  /** The readings kept for the topic, the newest first. */
  of(cluster: string, topic: string): KeptRead[] {
    return this.all.filter((x) => x.cluster === cluster && x.topic === topic);
  }

  /** A reading that just came back: the newest of the tab; a fourth, on any topic, pushes out the oldest. One already kept (the same moment) is not kept twice. */
  add(r: KeptRead) {
    if (this.all.some((x) => x.at === r.at && x.cluster === r.cluster && x.topic === r.topic)) return;
    this.all = [r, ...this.all].slice(0, KEPT);
  }

  drop(cluster: string, topic: string, at: number) {
    this.all = this.all.filter((x) => !(x.at === at && x.cluster === cluster && x.topic === topic));
  }

  /** The logout: no reading stays in the tab. */
  clear() {
    this.wanted = undefined;
    this.all = [];
  }
}

export const lastReads = new LastReads();
