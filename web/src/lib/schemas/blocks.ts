// The blocks of the subjects of the registry (v34, lot D5): one column per subject, grouped by family. Pure: no clock, no fetch.
import type { SchemaItem, SchemaType } from '../api/ecosystem';

/** The one request that draws the blocks: `schemaPageMax` of internal/clusters/schemas.go. Past it, "N others". */
export const SCHEMA_BLOCKS_MAX = 500;
/** Past this many versions the column stops growing and carries a stroke. */
export const COLUMN_VERSIONS_MAX = 12;

/** The family of a level (TRANSITIVE dropped): b BACKWARD, f FORWARD, u FULL, n NONE; x when the detail is not read. */
export type LevelColor = 'b' | 'f' | 'u' | 'n' | 'x';

export interface Column {
  subject: string;
  family: string;
  type?: SchemaType;
  versions: number;
  /** Height in px of the tight drawing: 6 plus 3 per version, 12 versions at most (`heightIn` scales it). */
  height: number;
  /** The name under the column of the large drawing. */
  short: string;
  /** More versions than the height says: a stroke on top. */
  capped: boolean;
  level?: string;
  color: LevelColor;
  /** No level of its own: the one of the registry applies (a pale column). */
  inherited: boolean;
  /** Every version was deleted without being removed. */
  deleted: boolean;
  /** Listed, and its detail is not read yet. */
  unread: boolean;
  /** Changed on the period; a change with no known date (at 0 or absent) is never counted. */
  changed: boolean;
  changedAt?: number;
  topics?: number;
}

export interface Family {
  name: string;
  columns: Column[];
}

export interface Blocks {
  families: Family[];
  /** The columns drawn. */
  shown: number;
  /** The subjects of the registry that the page does not draw (`total` minus `shown`). */
  others: number;
}

/** The three drawings of the blocks, chosen by the number of columns: wide and named while the registry is small, then medium, then the dense one of the mock-up. */
export type Density = 'large' | 'medium' | 'tight';
export interface DensityShape {
  /** Width of a column, px. */
  col: number;
  /** Height of the track, px; the columns are proportional to it. */
  track: number;
  /** The short name under the column and the count of versions on it. */
  names: boolean;
}
/** Up to this many columns the drawing is large, then medium up to the second bound, then tight. */
export const DENSITY_LARGE_MAX = 40;
export const DENSITY_MEDIUM_MAX = 160;
export const DENSITIES: Record<Density, DensityShape> = {
  large: { col: 56, track: 120, names: true },
  medium: { col: 14, track: 80, names: false },
  tight: { col: 8, track: 50, names: false },
};

/** The density of the drawing: a pure function of the number of columns. */
export function densityOf(columns: number): Density {
  return columns <= DENSITY_LARGE_MAX ? 'large' : columns <= DENSITY_MEDIUM_MAX ? 'medium' : 'tight';
}

/** Up to the first dot, else up to the last dash, else the whole name. */
export function familyOf(subject: string): string {
  const dot = subject.indexOf('.');
  if (dot > 0) return subject.slice(0, dot);
  const dash = subject.lastIndexOf('-');
  if (dash > 0) return subject.slice(0, dash);
  return subject;
}

/** What the family leaves of the subject (`orders-value` in `orders`: `value`); the whole name when nothing is left. */
export function shortOf(subject: string, family: string): string {
  const rest = subject.startsWith(family) ? subject.slice(family.length).replace(/^[.-]+/, '') : subject;
  return rest || subject;
}

/** Height in px of a column in a track: the tight height (6 plus 3 per version, 12 at most) scaled to the track. */
export function heightIn(versions: number | undefined, track: number, scale?: number): number {
  if (scale === undefined) return Math.round((heightOf(versions) * track) / DENSITIES.tight.track);
  // A scale given (the large drawing): the tallest column of the page reaches 85% of the track, the others in proportion, from a floor of 10%.
  return Math.round(track * (0.1 + (0.75 * Math.min(Math.max(versions ?? 0, 0), scale)) / scale));
}

/** The scale of the heights of the large drawing: the most versions a column carries, kept between 4 and 12 (past 12 the stroke says it). */
export function scaleOf(maxVersions: number): number {
  return Math.min(Math.max(maxVersions, 4), COLUMN_VERSIONS_MAX);
}

export function colorOf(level: string | undefined): LevelColor {
  switch ((level ?? '').replace('_TRANSITIVE', '')) {
    case 'BACKWARD':
      return 'b';
    case 'FORWARD':
      return 'f';
    case 'FULL':
      return 'u';
    case 'NONE':
      return 'n';
    default:
      return 'x';
  }
}

export function heightOf(versions: number | undefined): number {
  return Math.min(Math.max(versions ?? 0, 0), COLUMN_VERSIONS_MAX) * 3 + 6;
}

/** `changedSince`: the start of the period (ms); a change is on the period when it is known and not before it. */
export function columnOf(it: SchemaItem, changedSince: number): Column {
  const versions = it.versions ?? 0;
  const unread = !!it.unread;
  return {
    subject: it.subject,
    family: familyOf(it.subject),
    type: it.type,
    versions,
    height: heightOf(versions),
    short: shortOf(it.subject, familyOf(it.subject)),
    capped: versions > COLUMN_VERSIONS_MAX,
    level: it.level,
    color: unread ? 'x' : colorOf(it.level),
    inherited: !it.own,
    deleted: !!it.deleted,
    unread,
    changed: !!it.changed_at && it.changed_at >= changedSince,
    changedAt: it.changed_at,
    topics: it.topics,
  };
}

/** The sort the server knows (`sort` of the address). */
export type SchemaSort = 'name' | 'versions' | 'changed';

/** The blocks of a page: at most 500 columns, families by name (or in the order of the sort), the subjects in the order the page gives them.
 *  `total` is the count the registry gives for the filters; what it has beyond the columns is "others". */
export function blocksOf(items: SchemaItem[], total: number, changedSince: number, by: SchemaSort = 'name'): Blocks {
  const used = items.slice(0, SCHEMA_BLOCKS_MAX);
  const byName = new Map<string, Column[]>();
  for (const it of used) {
    const c = columnOf(it, changedSince);
    const list = byName.get(c.family);
    if (list) list.push(c);
    else byName.set(c.family, [c]);
  }
  // By name the families are in alphabetical order; by versions or by change the server's order stands: a family comes where its first subject does.
  const entries = [...byName.entries()];
  const families = (by === 'name' ? entries.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)) : entries).map(([name, columns]) => ({ name, columns }));
  return { families, shown: used.length, others: Math.max(total, items.length) - used.length };
}
