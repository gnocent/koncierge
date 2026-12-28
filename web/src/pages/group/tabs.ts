// The tabs of the page of a consumer group: what each receives, and the table that plugs it in (one line a tab).
import type { Chosen } from '../../lib/groupChoice';
import type { Component, Snippet } from 'svelte';
import type { Closed } from '../../lib/actions';
import type { GroupDetail } from '../../lib/api';
import type { GroupData } from '../../lib/groupData.svelte';
import Activity from './activity/Activity.svelte';
import Description from './description/Description.svelte';
import History from './history/History.svelte';
import Lag from './lag/Lag.svelte';
import Members from './members/Members.svelte';
import Settings from './settings/Settings.svelte';
import Share from './share/Share.svelte';

export type View = 'flow' | 'description' | 'topics' | 'members' | 'access' | 'activity';

/** A tab receives everything and reads nothing itself, unless its sheet names it. */
export interface TabProps {
  cluster: string;
  name: string;
  /** The address of the cluster. */
  base: string;
  /** Keeps the date and the period in a link. */
  keep: (path: string, extra?: Record<string, string | undefined>) => string;
  /** ms; undefined: live. */
  at: number | undefined;
  /** Why nothing can be written, as the page says it; null when it can. */
  shut: Closed | null;
  /** The period of the foot. */
  win: string | null;
  /** The detail read by the page: the exact figures come from here. */
  group: GroupDetail;
  /** The series and the events. */
  data: GroupData;
  /** The switch « critical » of the consumer group, as the page holds it. */
  critique?: Snippet;
  /** The detail of the chosen object, drawn in the right column (bindable). */
  droite?: Snippet;
  /** The object the tab shows, chosen or by itself. */
  onshown?: (chosen: Chosen | null) => void;
}

export const TABS: Record<View, Component<TabProps, {}, 'droite'>> = {
  flow: Activity,
  description: Description,
  topics: Lag,
  members: Members,
  access: Settings,
  activity: History,
};

/** The same for a share group, which has tabs of its own. */
export const SHARE_TABS: Partial<Record<View, Component<TabProps, {}, 'droite'>>> = { topics: Share, access: Settings, activity: History };
