// What a frieze of bands is given, and what it hands back to the drawing of each band.
import type { Snippet } from 'svelte';
import type { Cells } from '../../../lib/fil';
import type { Tint } from '../../../lib/groupDraw';
import type { Picto } from '../../../lib/pictos';
import type { ReadLine } from '../../../lib/readout';

export type FriezeTone = 'warn' | 'bad';

export interface FriezeRow { name: string; values: string[]; level?: FriezeTone }
/** A row of a band with its own curves: its name at the left, its values at the right, at the same height; chosen like a band. */
export interface FriezeLane extends FriezeRow {
  id: string;
  /** The name of the object it draws, for the explanation of the screen (`data-objet`). */
  objet?: string;
  pickable?: boolean;
  /** Chosen, and a second click opens it alone: its name, for the bubble and the magnifying glass. */
  zoom?: string;
  /** In a band with a `section`: the words under the name, the bubble of the name, the cells under the columns (`values` is not read). */
  sub?: string;
  tip?: string;
  cells?: FriezeCell[];
  /** A line that gathers the others: its name in grey. */
  rest?: boolean;
  /** Framed in amber. */
  warn?: boolean;
  /** Its least and most height in pixels; `span`: its highest value above the axis plus below, when the section is `common`. */
  min?: number;
  most?: number;
  span?: number;
  /** Hatched from the start to an instant, in its own words. */
  gap?: { to: number; words: string };
}
export interface FriezeCell { words: string; tone?: FriezeTone; muted?: boolean }
/** A column of a section: `start` for a share or a lag, against the curves; `end`, the default, from the right edge. */
export interface FriezeCol { words: string; paint?: Tint; align?: 'start' | 'end' }

/** `part`: its share of the height; `rows`: the values at the right, already written for the instant `at`; `head`: the names of their
 *  columns. A frieze where a band or a line has a `min` sizes by `min` and `most` (`lib/friezeLayout`) and not by `part`. */
export interface FriezeBand {
  id: string;
  /** The zone of the explanation of the screen that this band is (`data-anchor`). */
  anchor?: string;
  icon: Picto;
  name: string;
  sub?: string;
  part?: number;
  min?: number;
  most?: number;
  /** The bubble of the name. */
  tip?: string;
  /** A title of its own over named lines; `rows` and `sub` are not read. `common`: the lines share one scale. */
  section?: { note?: string; tip?: string; cols: FriezeCol[]; common?: boolean };
  rows: FriezeRow[];
  head?: string[];
  pickable?: boolean;
  lanes?: FriezeLane[];
  /** The curves of the band under the pointer: a line each at the column `col`, the date being the frieze's. `aimed`: the `key` of the
   *  nearest curve; `lane`: the line of the band under the pointer. A band without it says nothing beside the pointer. */
  read?: (col: number, aimed: string | undefined, lane: string | undefined) => ReadLine[] | { lines: ReadLine[]; more?: string };
  /** A button under the name of the band. */
  action?: { words: string; pressed?: boolean; onpick: () => void; testid: string };
}

/** A change on the first line; `to`: how long it lasted, drawn over the whole height; `shut`: filtered out. Instants in milliseconds. */
export interface FriezePill { id: string; from: number; to?: number; icon: Picto; words: string; short: string; tone?: FriezeTone; shut?: boolean }
/** A moment that crosses every band; `to`: it lasts, under a light veil. */
export interface FriezeMark { at: number; /** A gesture is a point, an operation a band over its duration; the others are lines. */ kind?: 'gesture' | 'operation'; to?: number; words?: string; /** What its bubble says, when it is not its words: a fold says its count and the words of each of its marks. */ tip?: string; tone?: FriezeTone; /** The side of its words, when the room does not decide. */ side?: 'left' | 'right'; /** A light band from one thin line at its start, folded with those that start close; says the words of `count` starts. */ fold?: (count: number) => string }
/** Not collected; `bands`: the only bands it covers. */
/** Without width (`from` is `to`), its words alone, at the place its screen chose for them. */
export interface FriezeHole { from: number; to: number; words?: string; bands?: string[] }

export interface CurveLook {
  paint?: Tint;
  /** The period compared: one thin line, on the same scale. */
  past?: Cells;
  /** The width of the line, 1.75 by default. */
  width?: number;
  /** A dashed line with nothing under it. */
  dash?: boolean;
  /** The `key` of its line in the `read` of its band: a ring stands on it under the pointer. */
  key?: string;
}

/** `y0`: the y of zero; `h`: the pixels of `max`, negative downwards. */
export interface FriezeTools {
  a: number;
  b: number;
  at: number | null;
  /** The column looked at: `at`, or the last one. */
  col: number;
  x: (t: number) => number;
  mid: (col: number) => number;
  level: Snippet<[y: number, words: string, o?: { rule?: boolean }]>;
  base: Snippet<[y: number]>;
  sep: Snippet<[y: number]>;
  curve: Snippet<[cells: Cells, y0: number, h: number, max: number, look?: CurveLook]>;
  peak: Snippet<[cells: Cells, y0: number, h: number, max: number, say: (v: number, col: number) => string, paint?: Tint]>;
  said: Snippet<[x: number, y: number, words: string, o?: { end?: boolean; muted?: boolean }]>;
  dot: Snippet<[y: number, paint?: Tint]>;
  /** Hatches a part of a band: from an instant to another, `h` high at `y`. */
  hole: Snippet<[from: number, to: number, y: number, h: number]>;
}

/** `k`: pixels of one unit, in a section whose lines share one scale. */
export interface FriezeBox { x: number; y: number; h: number; F: FriezeTools; lanes: { id: string; y: number; h: number }[]; k?: number }
