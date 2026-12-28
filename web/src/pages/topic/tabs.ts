// The redrawn tabs of the page of a topic: what each receives, and the table that plugs it in (one line a tab).
import type { Way } from '../../lib/ways';
import type { Component, Snippet } from 'svelte';
import type { Closed } from '../../lib/actions';
import type { ActionBody, ClusterMap, Flow, TopicDetail, TopicMasking, TopicRow, TopicTimeline } from '../../lib/api';
import type { Etat } from '../../lib/frame.svelte';
import type { MarksRead } from '../../lib/marksRead.svelte';
import type { parseMarksScope } from '../../lib/marks';
import About from './about/About.svelte';
import Live from './live/Live.svelte';
import Parts from './parts/Parts.svelte';
import Past from './past/Past.svelte';
import Readers from './readers/Readers.svelte';
import Settings from './settings/Settings.svelte';

/** The gestures of the page, as its bar names them. */
export type Acting = 'partitions' | 'delete' | 'purge' | 'copy' | 'replay' | 'move' | 'replication' | 'leaders' | 'rebalance' | 'align';
export type Open = (acting: Acting, set?: { initial?: ActionBody; total?: number }) => void;

/** A tab receives everything the page knows and reads itself only what its own sheet names. */
export interface TabProps {
  cluster: string;
  name: string;
  /** The address of the cluster. */
  base: string;
  /** Keeps the date and the period in a link. */
  keep: (path: string, extra?: Record<string, string | undefined>) => string;
  /** ms; undefined: live. */
  at: number | undefined;
  /** The period of the foot. */
  win: string | null;
  topic: TopicDetail;
  map: ClusterMap;
  /** null on the tabs that read their own flows (`summary`, `description`). */
  flow: Flow | null;
  timeline: TopicTimeline | null;
  etat: Etat | undefined;
  /** When the topic was last read (ms), if the cluster cannot be reached. */
  mute: number | undefined;
  /** Why nothing can be written; null when it can. */
  shut: Closed | null;
  /** The person operates this cluster and the view is live: the catalogue and the critical mark may be written. */
  editable: boolean;
  /** Writes back what the person has just saved of the summary of the topic. */
  patch: (summary: Partial<TopicRow>) => void;
  withSchemas: boolean;
  configSeed: Record<string, string | null> | undefined;
  masking: TopicMasking | null;
  maskingDenied: boolean;
  /** How many masking rules hide something of this topic. */
  hidden: number;
  marksScope: ReturnType<typeof parseMarksScope>;
  markRead: MarksRead;
  open: Open;
  /** Opens the editor of the configuration on these settings; null: back to the default. */
  propose: (config: Record<string, string | null>) => void;
  /** The form that a plan opened is closed: the plan is spent. */
  seedDone: () => void;
  /** The right column, the exports and the gesture « Modifier » of the bar (bindable). */
  droite?: Snippet;
  pied?: Snippet;
  /** The ways out of the topic this tab adds at the foot of the column, before the flow. */
  voies?: Way[];
  /** The advice of the tab, under that of the page in « Que faire ? » (bindable). */
  conseils?: NonNullable<Etat['conseils']>;
  /** `blocked`: why it cannot be done now. */
  edit?: { run: () => void; blocked?: string };
}

export type TopicTab = 'summary' | 'description' | 'consumers' | 'partitions' | 'config' | 'activity';

export const TABS: Partial<Record<TopicTab, Component<TabProps, {}, 'droite' | 'pied' | 'conseils' | 'edit' | 'voies' | ''>>> = {
  summary: Live,
  description: About,
  partitions: Parts,
  config: Settings,
  activity: Past,
  consumers: Readers,
};
