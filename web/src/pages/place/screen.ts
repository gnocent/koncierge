// What `Racks.svelte` gives to each of the three screens of the physical view.
import type { Snippet } from 'svelte';
import type { BrokerHealth } from '../../lib/brokerHealth.svelte';
import type { Poll } from '../../lib/poll.svelte';
import type { Reading } from '../../lib/reading.svelte';
import type { Kept } from './kept.svelte';

export interface PlaceProps {
  cluster: string;
  base: string;
  at: number | undefined;
  keep: (path: string, extra?: Record<string, string | undefined>) => string;
  register: (p: Poll) => void;
  /** The levels above the screen and the banners of the cluster: the page gives them. */
  fil?: { label: string; type?: string; href: string }[];
  banners?: Snippet;
  /** Gives the reading of the page to the frame (banners, replay window, crumbs); `null` when the page goes. */
  onreading?: (r: Reading | null) => void;
  /** The reading common to the three screens: going from one to another reads nothing again. */
  reading: Reading;
  health: BrokerHealth;
  kept: Kept;
}
