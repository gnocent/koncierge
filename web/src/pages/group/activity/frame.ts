// The frame of the drawing of Activity: its columns, its one scale of time (the period, now, then what is to come) and the place of each
// band, in the order of the drawing. Pure: no Svelte, no DOM, no clock. Times are in seconds, lengths in px.
import type { RebalanceEvent } from '../../../lib/groupFacts.ts';
import { dayStory } from './facts.ts';
import { layout, TOP, type DayLayout, type DayStory } from '../../../lib/groupDay.ts';
import { crowdLines, crowdStory, type CrowdLines, type CrowdStory } from '../../../lib/groupCrowd.ts';
import type { LagGridAll } from '../../../lib/api/groups.ts';
import { crowdBands, type CrowdBands } from './crowd.ts';
import { timeAxis, type TimeAxis } from '../../../lib/groupDraw.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';

export interface Band { y: number; h: number }

export interface DayFrame {
  model: GroupModel;
  story: DayStory;
  layout: DayLayout;
  axis: TimeAxis;
  /** `l`: where the drawing starts after the names; `x0` to `xe`: the columns read; `xn`: now; `x1`: the end of what is to come; `v0`, `v1`: the values of the moment. */
  x: { l: number; x0: number; xe: number; xn: number; x1: number; v0: number; v1: number };
  /** A past date whose positions by partition are no longer kept: only the rebalances and what is not read are drawn. */
  gone: boolean;
  /** Seconds drawn after now; 0 at a past date. */
  ahead: number;
  w: number;
  h: number;
  /** For a large group, or when the ordinary bands do not fit: the bands of the members and of the lines say the whole. */
  crowd: { story: CrowdStory; lines: CrowdLines; bands: CrowdBands } | null;
  /** When a lag that was already there began to rise again, s; null without such a moment. */
  rises: number | null;
  y: { flux: Band; topics: Band; members: Band; turns: Band | null; partitions: Band; tank: Band };
}

/** The width of the margin of what was not collected, with its gap (`TimeMarks`). */
const FOLD = 96;
const NAMES = 134;
const FOOT = 28;
const GAP = 11;
const GONE_LINE = 34;

export function dayFrame({ model, events, w, h, past, offsetMin, rising = null, served = null }: { model: GroupModel; events: RebalanceEvent[]; w: number; h: number; past: false | number; offsetMin: number | ((t: number) => number); rising?: number | null; served?: LagGridAll | null }): DayFrame {
  const s = dayStory(model, events);
  const L = layout(model, s, h);
  const { win, now, cut } = model;
  const x0 = cut ? NAMES + FOLD : NAMES, x1 = w - 172;
  // What is to come takes a quarter of the period, a day at most, and half of what is read when the period was cut.
  const read = now - win.from;
  const ahead = past ? 0 : cut ? Math.max(1, Math.round(read / 7200)) * 1800 : Math.min(86_400, Math.max(1, Math.round(read / 4 / 1800)) * 1800);
  const axis = timeAxis({ from: win.from, now, ahead, short: cut || read < 20 * 3600, past, x0, x1, offsetMin });

  const gone = !!past && !model.rows.length;
  let at = TOP;
  const band = (height: number): Band => {
    const b = { y: at, h: height };
    at += height + GAP;
    return b;
  };
  // The line that says why takes the place of the bands of the partitions.
  const none = { y: TOP, h: 0 };
  if (gone) at += GONE_LINE;
  let crowd: DayFrame['crowd'] = null;
  if (!gone && (model.crowd || !L.fits)) {
    const cs = crowdStory(model), lines = crowdLines(model, served);
    const bands = crowdBands({ h, tall: cs.tall.length, thin: cs.thin.length, equal: cs.equal, none: model.manual || !model.members.length, turns: !!s.turns.length, one: model.topics.length === 1, lines: lines.rows, late: model.total.late > 0 });
    crowd = { story: cs, lines, bands };
    Object.assign(L, { flux: bands.flux, topic: 20, topics: model.topics.length === 1 ? 1 : 0, turns: bands.turns, fits: true });
  }
  const flux = gone ? none : band(L.flux);
  const topics = gone || !L.topics ? none : band(L.topics * (L.topic + 4) - 4);
  const members = gone ? none : crowd ? band(crowd.bands.members) : band(L.machines ? 18 + L.machines * (L.machine + 5) - 5 + (s.alone.length ? 17 : 0) : 46);
  const turns = L.turns ? band(L.turns) : null;
  const partitions = gone ? none : crowd ? band(crowd.bands.topics) : band((L.folded ? 18 : 0) + L.nLate * L.late + (L.nLate && L.nCalm ? 5 : 0) + L.nCalm * L.calm);
  const tank = { y: at, h: Math.max(0, h - FOOT - at) };

  const rises = risesOf(model, s, rising);

  return {
    model, story: s, gone, crowd, rises, layout: L, axis,
    x: { l: NAMES, x0, xe: Math.min(axis.x(now), axis.x(win.from + win.cols * win.step)), xn: axis.x(now), x1, v0: w - 160, v1: w - 14 },
    ahead, w, h,
    y: { flux, topics, members, turns, partitions, tank },
  };
}

/** The server dates the rise: told apart when the lag began before the window, or more than half an hour before it. */
export function risesOf({ win, now }: GroupModel, s: DayStory, rising: number | null): number | null {
  const sp = s.spell;
  return rising !== null && sp && sp.until === undefined && rising > win.from && rising < now && (sp.since === undefined || rising - sp.since > 1800) ? rising : null;
}

/** What is chosen in the drawing. */
export type { Chosen } from '../../../lib/groupChoice.ts';
