// The choices of the block menu and their conversion to a block: pure, no Svelte (unit tests: `npm run test:unit`).
import type { DashboardBlock, DashboardCatalogue, DashboardDraft, DashboardSelection, DashboardView, DraftVerdict } from './api/dashboard';

/** What the user has chosen in the menu; `title` '' is the title of the server, `sized` says the size was touched. */
export interface Choices {
  id: string;
  clusters: string[];
  object: DashboardBlock['object'];
  selection: DashboardSelection;
  measure: string;
  window: DashboardBlock['window'];
  form: string;
  reduce: DashboardBlock['reduce'];
  scale?: 'shared' | 'own';
  usual?: boolean;
  measureY?: string;
  measureSize?: string;
  title: string;
  w: number;
  h: number;
  sized: boolean;
}

/** A new block identifier: `b` and 10 hexadecimal characters (crypto.randomUUID is absent outside a secure context). */
export function newId(): string {
  const a = new Uint8Array(5);
  crypto.getRandomValues(a);
  return 'b' + Array.from(a, (x) => x.toString(16).padStart(2, '0')).join('');
}

/** The block of the choices; the size is 0 (the server's) until the user has touched it. */
export function blockOf(c: Choices): DashboardBlock {
  const b: DashboardBlock = {
    id: c.id, form: c.form, title: c.title, w: c.sized ? c.w : 0, h: c.sized ? c.h : 0, clusters: c.clusters,
    object: c.object, selection: c.selection, measure: c.measure, reduce: c.reduce, window: c.window,
  };
  if (c.scale) b.scale = c.scale;
  if (c.usual) b.usual = true;
  if (c.form === 'quadrant') {
    if (c.measureY) b.measure_y = c.measureY;
    if (c.measureSize) b.measure_size = c.measureSize;
  }
  return b;
}

/** The block to save: without its measure when the verdict of its form says the form is admitted only without one (the choices keep the measure, so that the other forms are judged with it). */
export function savedBlockOf(c: Choices, verdict?: DraftVerdict): DashboardBlock {
  const b = blockOf(c);
  return verdict?.bare ? { ...b, measure: '' } : b;
}

/** The choices that edit a block: its size counts as touched, the block keeps it. */
export function choicesOf(b: DashboardBlock): Choices {
  const c: Choices = {
    id: b.id, clusters: b.clusters, object: b.object, selection: b.selection, measure: b.measure, window: b.window,
    form: b.form, reduce: b.reduce, title: b.title, w: b.w, h: b.h, sized: true,
  };
  if (b.scale) c.scale = b.scale;
  if (b.usual) c.usual = true;
  if (b.form === 'quadrant') {
    if (b.measure_y) c.measureY = b.measure_y;
    if (b.measure_size) c.measureSize = b.measure_size;
  }
  return c;
}

const measuresOf = (cat: DashboardCatalogue, object: string) => cat.measures.filter((m) => m.object === object);

// The default selection and measure of an object: all of it when it is small enough, else the top 5 by the first measure.
function defaults(object: string, cat: DashboardCatalogue): Pick<Choices, 'selection' | 'measure'> {
  const measure = (measuresOf(cat, object).find((m) => m.available) ?? measuresOf(cat, object)[0])?.name ?? '';
  const count = cat.objects.find((o) => o.name === object)?.count ?? 0;
  const selection: DashboardSelection = count <= cat.limits.selection ? { mode: 'all' } : { mode: 'top', n: 5, by: measure };
  return { selection, measure };
}

/** Choices whose measure is empty (a block of the form cluster_state, which has none) take the default measure of their object, so that the other forms are not greyed for « measure ». */
export function fillMeasure(c: Choices, cat: DashboardCatalogue): Choices {
  return c.measure === '' ? { ...c, measure: defaults(c.object, cat).measure } : c;
}

/** The choices of a new panel: the first object that has some, its first measure, 24 h if admitted, the line, one series each. */
export function startChoices(cluster: string | undefined, cat: DashboardCatalogue): Choices {
  const object = (cat.objects.find((o) => o.count > 0) ?? cat.objects[0])?.name ?? 'topic';
  return {
    id: newId(), clusters: cluster ? [cluster] : [], object: object as Choices['object'], ...defaults(object, cat),
    window: (cat.windows.includes('24h') ? '24h' : cat.windows[0]) as Choices['window'],
    form: 'line', reduce: 'each', title: '', w: 0, h: 0, sized: false,
  };
}

/** Another object: the selection and the measure go back to their defaults and the usual band is dropped. */
export function withObject(c: Choices, object: string, cat: DashboardCatalogue): Choices {
  const { usual: _u, measureY: _y, measureSize: _s, ...rest } = c;
  return { ...rest, object: object as Choices['object'], ...defaults(object, cat) };
}

/** Another measure (the usual band is dropped: it belongs to the measure). */
export function withMeasure(c: Choices, measure: string): Choices {
  const { usual: _u, ...rest } = c;
  return { ...rest, measure };
}

/** Another form: the current reduction stays if the verdict admits it, else the first admitted; `usual` only for the line, `scale` only for multiples. */
export function withForm(c: Choices, form: string, verdict?: DraftVerdict): Choices {
  const { usual, scale, measureY, measureSize, ...rest } = c;
  const out: Choices = { ...rest, form };
  if (verdict && verdict.reduces.length && !verdict.reduces.includes(c.reduce)) out.reduce = verdict.reduces[0] as Choices['reduce'];
  if (usual && form === 'line') out.usual = usual;
  if (scale && form === 'multiples') out.scale = scale;
  if (form === 'quadrant') {
    if (measureY) out.measureY = measureY;
    if (measureSize) out.measureSize = measureSize;
  }
  return out;
}

// The order of the families of measures (plans/v056-notes/mesures.md).
const FAMILIES = ['traffic', 'storage', 'requests', 'process', 'replication', 'rate', 'size', 'reading', 'lag', 'state', 'system', 'disk', 'network'];

/** The measures of an object by family; an agent measure that is not available is left out and counted in `hidden`. */
export function measureGroups(cat: DashboardCatalogue, object: string): { groups: { family: string; measures: { name: string; agent: boolean }[] }[]; hidden: number } {
  const by = new Map<string, { name: string; agent: boolean }[]>();
  let hidden = 0;
  for (const m of measuresOf(cat, object)) {
    const agent = m.agent !== '';
    if (agent && !m.available) {
      hidden++;
      continue;
    }
    by.set(m.family, [...(by.get(m.family) ?? []), { name: m.name, agent }]);
  }
  const rank = (f: string) => (FAMILIES.includes(f) ? FAMILIES.indexOf(f) : FAMILIES.length);
  const groups = [...by.keys()].sort((a, b) => rank(a) - rank(b)).map((family) => ({ family, measures: by.get(family)! }));
  return { groups, hidden };
}

/** The measures of an object by family, those in `exclude` left out (the other axes of the quadrant); an empty family is left out. */
export function measuresWithout(cat: DashboardCatalogue, object: string, exclude: string[]): { family: string; measures: { name: string; agent: boolean }[] }[] {
  return measureGroups(cat, object).groups
    .map((g) => ({ family: g.family, measures: g.measures.filter((m) => !exclude.includes(m.name)) }))
    .filter((g) => g.measures.length);
}

/** The quadrant takes its vertical axis: the one kept if still offered, else the first measure that is not the horizontal one. */
export function withQuadrantAxes(c: Choices, cat: DashboardCatalogue): Choices {
  if (c.form !== 'quadrant') return c;
  const out = { ...c };
  const ys = measuresWithout(cat, c.object, [c.measure]).flatMap((g) => g.measures.map((m) => m.name));
  if (!out.measureY || !ys.includes(out.measureY)) out.measureY = ys[0];
  if (out.measureY === undefined) delete out.measureY;
  if (out.measureSize && (out.measureSize === c.measure || out.measureSize === out.measureY)) delete out.measureSize;
  return out;
}

/** The forms in the order of the catalogue: admitted, or refused with the key and parameters of the reason. */
export function formChoices(cat: DashboardCatalogue, verdicts: DraftVerdict[]): { form: string; group: string; ok: boolean; why?: { key: string; params: Record<string, string | number> } }[] {
  return cat.forms.map((f) => {
    const v = verdicts.find((x) => x.form === f.name);
    if (!v || v.ok) return { form: f.name, group: f.group, ok: true };
    let why: { key: string; params: Record<string, string | number> };
    if (v.code === 'object') why = { key: 'dashboard.menu.why.object', params: { objects: f.objects.join(', ') } };
    else if (v.code === 'window') why = { key: 'dashboard.menu.why.window', params: { windows: f.windows.join(', ') } };
    else if (v.code === 'objects' && v.n !== undefined && v.max !== undefined && v.n > v.max) why = { key: 'dashboard.menu.why.atMost', params: { max: v.max } };
    else if (v.code === 'objects' && v.n !== undefined && v.min !== undefined && v.n < v.min) why = { key: 'dashboard.menu.why.atLeast', params: { min: v.min } };
    else why = { key: `dashboard.refusal.${v.code ?? 'other'}`, params: { min: v.min ?? 0, max: v.max ?? 0, n: v.n ?? 0 } };
    return { form: f.name, group: f.group, ok: false, why };
  });
}

export const FORM_GROUPS = ['now', 'time', 'compare', 'structure'] as const;

/** The choices gathered by family, in the order now, time, compare, structure (the order of the catalogue inside); an empty family is left out. */
export function groupForms<T extends { group?: string }>(choices: T[]): { group: string; items: T[] }[] {
  return FORM_GROUPS.map((g) => ({ group: g, items: choices.filter((c) => c.group === g) })).filter((x) => x.items.length > 0);
}

/** The sizes the − / + steps walk through, from the minimum to the maximum of the form: the width by 2 columns, the height interpolated. */
export function sizeLadder(form: { min: { w: number; h: number }; max: { w: number; h: number } }): { w: number; h: number }[] {
  const n = Math.max(1, Math.ceil((form.max.w - form.min.w) / 2) + 1);
  return Array.from({ length: n }, (_, i) => ({
    w: Math.min(form.max.w, form.min.w + 2 * i),
    h: n === 1 ? form.min.h : Math.round(form.min.h + ((form.max.h - form.min.h) * i) / (n - 1)),
  }));
}

/** One step of the ladder (dir -1 or +1) from the current size: the nearest rung, then the next; it stays at the ends. */
export function stepSize(ladder: { w: number; h: number }[], cur: { w: number; h: number }, dir: -1 | 1): { w: number; h: number } {
  let at = 0;
  ladder.forEach((s, i) => {
    if (Math.abs(s.w - cur.w) < Math.abs(ladder[at].w - cur.w)) at = i;
  });
  return ladder[Math.min(ladder.length - 1, Math.max(0, at + dir))];
}

/** A line of the panel as a label key and its parameters, ready for `t(key, params)`. */
export interface Line {
  key: string;
  params: Record<string, string | number>;
}

/** What the draft says of the place of block `id`: the refusal, the blocks shortened, the new block's free room, or the edited block's place and size. */
export function placeLine(draft: DashboardDraft, view: DashboardView, id: string): Line {
  if (draft.refuse) return { key: `dashboard.menu.place.refuse.${draft.refuse}`, params: { n: view.blocks.length } };
  if (draft.shortened?.length) {
    const titles = draft.shortened.map((s) => (view.blocks.find((b) => b.id === s) as DashboardBlock | undefined)?.title || s).join(', ');
    return { key: draft.shortened.length === 1 ? 'dashboard.menu.shortened.one' : 'dashboard.menu.shortened.other', params: { n: draft.shortened.length, titles } };
  }
  const old = view.blocks.find((b) => b.id === id);
  if (!old) return { key: 'dashboard.menu.place.free', params: {} };
  const nb = draft.block;
  if (nb && (nb.w !== old.w || nb.h !== old.h)) return { key: 'dashboard.menu.place.resized', params: { from: `${old.w}×${old.h}`, to: `${nb.w}×${nb.h}` } };
  return { key: 'dashboard.menu.place.kept', params: {} };
}

/** The count line of the selection: `object` is the key of the object's label (the page lowercases its text). */
export function selectionLine(count: number, total: number, object: string): Line {
  const params = { n: count, total, object: `dashboard.menu.obj.${object}` };
  return { key: count === 0 ? 'dashboard.menu.count.none' : 'dashboard.menu.count', params };
}

/** A long name cut in the middle, both ends kept (the full name goes in a tooltip). */
export function midCut(name: string, max = 24): string {
  if (name.length <= max) return name;
  const head = Math.ceil((max - 1) / 2);
  const tail = Math.floor((max - 1) / 2);
  return `${name.slice(0, head)}…${name.slice(name.length - tail)}`;
}
