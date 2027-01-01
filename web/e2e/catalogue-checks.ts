import type { BrowserContext, Page } from '@playwright/test';
import { createHash } from 'node:crypto';
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import type { Constat } from './catalogue-screens';
import { overlapping } from './overlap';

// The controls of the catalogue (v28, lot 7, step 2) and the following of the ↗ shortcuts (step 3). `runChecks` runs on every page the
// catalogue takes (four widths, both themes) and returns what it finds; `followShortcuts` runs at 1920 px in the light theme only.
//
//   overflow   (a) the page scrolls sideways, or an element comes out of its panel                       blocking
//   wrap       (b) the bar of a view, the tabs or the summary band on two lines                           blocking
//   cut        (c) a text cut by "…" with no bubble (title, aria-description, SVG <title>) on it or above   to sort
//   english    (d) a visible text that is the English of the dictionary while the screen is in French     to sort
//   raw-error  (d) a raw Go or Kafka error written out of a data area                                     to sort
//   units      (e) two units for one kind of value in a column, a row of blocks or a heatmap, or binary
//              and decimal units on one screen                                                            to sort
//   empty      (f) at 2560 and 3840 px, the panels cover less than 60 % of the width (light theme only)  to sort
//   overlap    (g) two texts of the labels of the Flux or of a bar cover each other (overlap.ts)           to sort
//   frame      (h) a screen that is not one Screen: two [data-testid="screen"], two lines 2, two h1, two side panels,
//              or a [role=toolbar] out of the header of the Screen                                          blocking
//   shortcut   (3)  a ↗ link or an « Ouvrir » entry whose page of arrival fails or does not name the object                     to sort
//
// Only `overflow`, `wrap` and `frame` fail the test of the screen; the others are listed in captures/catalogue/constats.json for the correction step.

type Found = Omit<Constat, 'screen' | 'width' | 'theme'>;
/** A finding before its control and its seriousness are set. */
type Item = Omit<Found, 'control' | 'severity'>;

/** At most this many findings of one control on one page (a page that shows the same defect fifty times is one defect). */
const PER_CONTROL = 20;
/** At most this many ↗ links followed on one screen. */
const LINKS_PER_SCREEN = 15;
/** The time one screen may spend following its links; the rest are left. */
const LINKS_BUDGET_MS = 120_000;
/** Below this share of the width of the window, the panels leave the screen empty (2560 and 3840 px). */
const FILLED = 0.6;

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');

// ------------------------------------------------------------------------------------------------------------------------------
// The dictionary (d): read from the source, never imported (the page of the application is not the place of Node).

let english: Set<string> | undefined;

/** The English values of web/src/lib/i18n/*.ts of two words or more, different from the French of the same key and from any French value. */
function englishValues(): Set<string> {
  if (english) return english;
  const literal = (lines: string[], open: RegExp) => {
    const from = lines.findIndex((l) => open.test(l));
    const to = lines.findIndex((l, i) => i > from && /^}/.test(l));
    if (from < 0 || to < 0) throw new Error('catalogue-checks: a dictionary of web/src/lib/i18n/ is not where it was');
    return new Function(`return {${lines.slice(from + 1, to).join('\n')}}`)() as Record<string, string>;
  };
  const dir = join(root, 'web/src/lib/i18n');
  const fr: Record<string, string> = {};
  const en: Record<string, string> = {};
  for (const file of readdirSync(dir).filter((f) => f.endsWith('.ts')).sort()) {
    const lines = readFileSync(join(dir, file), 'utf8').split('\n');
    Object.assign(fr, literal(lines, /^export const fr = \{/));
    Object.assign(en, literal(lines, /^export const en: Record/));
  }
  const frValues = new Set(Object.values(fr).map(norm));
  english = new Set();
  for (const [key, value] of Object.entries(en)) {
    const v = norm(value);
    // `{n}` and the like: the text on screen has the value in it, it cannot be compared whole.
    if (v.includes('{') || v.split(' ').length < 2 || v === norm(fr[key] ?? '') || frValues.has(v)) continue;
    english.add(v);
  }
  return english;
}

const norm = (s: string) => s.replace(/[\s  ]+/g, ' ').trim();

// ------------------------------------------------------------------------------------------------------------------------------
// The raw errors (d).

const RAW_ERRORS: [RegExp, string][] = [
  [/context deadline/i, 'context deadline'],
  [/connection refused/i, 'connection refused'],
  [/\bEOF\b/, 'EOF'],
  [/not available/i, 'not available'],
  [/\[object /, '[object …]'],
  [/\bundefined\b/, 'undefined'],
  [/\bNaN\b/, 'NaN'],
  [/^Error:/, 'Error:'],
  [/i\/o timeout|dial tcp|no such host/i, 'network error of Go'],
  // A Kafka error code (UNKNOWN_TOPIC_OR_PARTITION, GROUP_AUTHORIZATION_FAILED…), unless it is one of the names the screens give on purpose.
  [/\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b/, 'Kafka code'],
];

/**
 * Names in capitals the screens write on purpose (the vocabulary of Kafka that has no other name), never an error: kept apart from the
 * pattern so that a new one is a decision, written here with its reason.
 */
const KAFKA_NAMES = new Set<string>([
  // Types of time stamp of a topic (message.timestamp.type) and the like.
  'CREATE_TIME',
  'LOG_APPEND_TIME',
]);

// ------------------------------------------------------------------------------------------------------------------------------
// The units (e).

const UNIT = String.raw`(?:[KMGTP]iB|[KMGTP]io|[kKMGTP]B|[KMGTP]o|B|o)(?:/s)?`;
const QTY_SOURCE = String.raw`(\d[\d .,]*)\s?(${UNIT})(?![A-Za-z])`;
const BINARY = /\b[KMGTP](?:iB|io)\b/;
const DECIMAL = /\d\s?(?:[kKMGTP]B|[KMGTP]o)\b/;

interface Quantity {
  unit: string;
  kind: 'size' | 'rate';
  text: string;
}

/** The first quantity a text holds ("1,5 MiB", "12 KiB/s"); a zero is not one (it has no unit worth comparing). */
function quantity(text: string): Quantity | undefined {
  const m = new RegExp(QTY_SOURCE).exec(norm(text));
  if (!m) return undefined;
  const n = Number(m[1].replace(/ /g, '').replace(',', '.'));
  if (!(n > 0)) return undefined;
  return { unit: m[2], kind: m[2].endsWith('/s') ? 'rate' : 'size', text: m[0] };
}

/** The units that differ among values of the same kind: `[kind, [unit, example]…]` for each kind that has more than one. */
function unevenUnits(values: string[]): string[] {
  const kinds = new Map<string, Map<string, string>>();
  for (const v of values) {
    const q = quantity(v);
    if (!q) continue;
    const units = kinds.get(q.kind) ?? new Map<string, string>();
    if (!units.has(q.unit)) units.set(q.unit, q.text);
    kinds.set(q.kind, units);
  }
  return [...kinds.entries()].filter(([, units]) => units.size > 1).map(([kind, units]) => `${kind === 'rate' ? 'débit' : 'taille'} : ${[...units.values()].map((e) => `« ${e} »`).join(', ')}`);
}

// ------------------------------------------------------------------------------------------------------------------------------
// What the page says: one pass in the page, the judging in Node.

interface Survey {
  page: { scrollWidth: number; clientWidth: number; culprits: string[] };
  sticking: { sel: string; over: number; panel: string }[];
  wraps: { sel: string; what: string; soft: boolean }[];
  cuts: { sel: string; text: string; need: number; have: number }[];
  texts: { text: string; sel: string }[];
  columns: { sel: string; header: string; col: number; values: string[] }[];
  groups: { sel: string; values: string[] }[];
  panels: { left: number; right: number; count: number } | null;
  viewport: number;
}

/** Runs in the page: no import, no closure on Node. */
function survey(qtySource: string): Survey {
  const qty = new RegExp(qtySource);
  const vw = document.documentElement.clientWidth;
  const main = document.querySelector('main');
  const vis = (el: Element) => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && el.checkVisibility({ opacityProperty: true, visibilityProperty: true });
  };
  const short = (el: Element) => {
    const tag = el.tagName.toLowerCase();
    const id = el.getAttribute('data-testid');
    if (id) return `${tag}[data-testid="${id}"]`;
    if (el.id) return `${tag}#${el.id}`;
    const cls = [...el.classList].filter((c) => !c.startsWith('svelte-')).slice(0, 2);
    return cls.length ? `${tag}.${cls.join('.')}` : tag;
  };
  const words = (el: Element, n = 50) => ((el as HTMLElement).innerText ?? el.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, n);
  const out = (el: Element) => el.closest('svg') !== null && el.tagName.toLowerCase() !== 'svg';
  const clips = (cs: CSSStyleDeclaration) => cs.overflowX !== 'visible';
  const floats = (cs: CSSStyleDeclaration) => cs.position === 'absolute' || cs.position === 'fixed';

  // (a) The elements that come out of a limit (the panel, the window) on the right, in normal flow and not clipped on the way.
  const outside = (scope: Element, limit: number, within: Element) => {
    const hit = new Set<Element>();
    for (const el of scope.querySelectorAll('*')) {
      if (out(el) || el.getBoundingClientRect().right <= limit + 1 || !vis(el)) continue;
      if (el.closest('.tip-bubble, [role="tooltip"], .tip')) continue;
      let ok = true;
      for (let n: Element | null = el; n && ok; n = n === within ? null : n.parentElement) {
        const cs = getComputedStyle(n);
        if (floats(cs) || (n !== el && clips(cs))) ok = false;
      }
      if (ok) hit.add(el);
    }
    return [...hit].filter((el) => !el.parentElement || !hit.has(el.parentElement));
  };
  const sticking: Survey['sticking'] = [];
  for (const panel of main ? main.querySelectorAll('.panel') : []) {
    if (!vis(panel)) continue;
    const limit = panel.getBoundingClientRect().right;
    for (const el of outside(panel, limit, panel)) sticking.push({ sel: `${short(el)} « ${words(el, 30)} »`, over: Math.round(el.getBoundingClientRect().right - limit), panel: short(panel) });
  }
  const culprits = document.documentElement.scrollWidth > vw + 1 ? outside(document.body, vw, document.body).slice(0, 3).map((el) => `${short(el)} « ${words(el, 30)} »`) : [];

  // (b) A bar, tabs or a band whose items do not share one line: one is wholly under another.
  const wraps: Survey['wraps'] = [];
  const stacked = (items: Element[]) => {
    const rects = items.filter(vis).map((e) => e.getBoundingClientRect());
    return rects.some((a) => rects.some((b) => b.top >= a.bottom - 1));
  };
  // `soft`: one of the items is a group of choices that wraps by itself (the names of the clusters, of the teams: it is their number that
  // makes the second line, not the width): listed to sort, it does not fail the test.
  const lines = (box: Element, items: Element[], what: string) => {
    if (!stacked(items)) return;
    const soft = items.some((i) => vis(i) && stacked([...i.children]));
    wraps.push({ sel: short(box), what: soft ? `${what} (un groupe de choix prend déjà plusieurs rangées : leur nombre, pas la largeur)` : what, soft });
  };
  for (const bar of document.querySelectorAll('.viewbar')) if (vis(bar)) lines(bar, [...bar.children], 'barre de vue sur plusieurs lignes');
  for (const tabs of document.querySelectorAll('.tabs')) if (vis(tabs)) lines(tabs, [...tabs.children], 'onglets sur plusieurs lignes');
  for (const band of document.querySelectorAll('[data-testid="summary-band"]')) {
    if (!vis(band)) continue;
    lines(band, [...band.children], 'bande de résumé sur plusieurs lignes');
    for (const v of band.querySelectorAll('.value')) lines(v, [...v.children], `valeur sur deux lignes dans la bande (${words(v, 30)})`);
  }

  // (c) A text cut by "…" or by a line clamp, with no bubble on it or above it up to the block that is clicked or the panel.
  const cuts: Survey['cuts'] = [];
  const said = (el: Element) => {
    for (let n: Element | null = el; n; n = n.parentElement) {
      if (n.getAttribute('title') || n.getAttribute('aria-description') || n.querySelector(':scope > title')) return true;
      if (n.matches('a, button, [role="button"], .panel') || n === main) return false;
    }
    return false;
  };
  const scopes = [...document.querySelectorAll('main, header')];
  const tops = scopes.filter((s) => !scopes.some((o) => o !== s && o.contains(s)));
  for (const scope of tops) {
    for (const el of scope.querySelectorAll('*')) {
      if (el.clientWidth === 0 || out(el)) continue;
      const cs = getComputedStyle(el);
      const ellipsis = cs.textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1;
      const clamp = cs.getPropertyValue('-webkit-line-clamp') !== 'none' && (el.scrollHeight > el.clientHeight + 1 || el.scrollWidth > el.clientWidth + 1);
      if ((!ellipsis && !clamp) || !vis(el) || said(el)) continue;
      cuts.push({ sel: short(el), text: words(el, 60), need: ellipsis ? el.scrollWidth : el.scrollHeight, have: ellipsis ? el.clientWidth : el.clientHeight });
    }
  }

  // (c, names of the flows) A name of a node of a flow cut though it would stand on three lines or fewer, or cut by "…" on one line: a bubble does not excuse it,
  // the name is read whole (only a name of more than three lines is cut, as a last resort).
  for (const el of document.querySelectorAll('[data-testid="flow-chart"] .name, [data-testid="broker-flow"] .nom, .miniflow .name')) {
    if (el.clientWidth === 0 || !vis(el)) continue;
    const cs = getComputedStyle(el);
    const lineHeight = parseFloat(cs.lineHeight) || parseFloat(cs.fontSize) * 1.2;
    const clamped = el.scrollHeight > el.clientHeight + 1;
    const ellipsis = cs.textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1;
    if (!clamped && !ellipsis) continue;
    if (!ellipsis && Math.ceil(el.scrollHeight / lineHeight - 0.05) > 3) continue;
    const sel = short(el);
    const text = words(el, 60);
    if (cuts.some((c) => c.sel === sel && c.text === text)) continue;
    cuts.push({ sel, text, need: ellipsis ? el.scrollWidth : el.scrollHeight, have: ellipsis ? el.clientWidth : el.clientHeight });
  }

  // (d) The text on show, outside the data (messages, mono, code, JSON, bubbles).
  const DATA = '.mono, pre, code, textarea, .tip-bubble, [role="tooltip"], .tip, .message, .kafka, [data-raw], script, style, title';
  const texts: Survey['texts'] = [];
  const seen = new Set<string>();
  for (const top of tops) {
    const walker = document.createTreeWalker(top, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const text = (n.textContent ?? '').replace(/[\s  ]+/g, ' ').trim();
      const parent = n.parentElement;
      if (!text || !parent || seen.has(text) || parent.closest(DATA) || !vis(parent)) continue;
      seen.add(text);
      texts.push({ text, sel: short(parent) });
    }
  }

  // (e) Columns of the tables, bands of blocks and values at the right of the heatmaps, that hold a quantity.
  const holds = (s: string) => qty.test(s.replace(/[\s  ]+/g, ' '));
  const columns: Survey['columns'] = [];
  for (const table of document.querySelectorAll('main table')) {
    if (!vis(table)) continue;
    const heads = [...table.querySelectorAll('thead th')].map((h) => words(h, 30));
    const cols = new Map<number, string[]>();
    for (const row of table.querySelectorAll('tbody tr')) {
      [...row.children].forEach((cell, i) => {
        const v = words(cell, 80);
        if (cell.tagName === 'TD' && v && holds(v) && vis(cell)) cols.set(i, [...(cols.get(i) ?? []), v]);
      });
    }
    for (const [col, values] of cols) columns.push({ sel: short(table), header: heads[col] ?? '', col: col + 1, values });
  }
  const groups: Survey['groups'] = [];
  for (const band of document.querySelectorAll('[data-testid="summary-band"]')) {
    const values = [...band.querySelectorAll('.value')].filter(vis).map((v) => words(v, 80)).filter(holds);
    if (values.length > 1) groups.push({ sel: `${short(band)} (blocs)`, values });
  }
  const heats = new Map<Element, string[]>();
  for (const v of document.querySelectorAll('[data-testid="heat-value"]')) {
    const heat = v.closest('.hmf') ?? document.body;
    const text = words(v, 80);
    if (vis(v) && holds(text)) heats.set(heat, [...(heats.get(heat) ?? []), text]);
  }
  for (const [heat, values] of heats) groups.push({ sel: `${short(heat)} (valeurs de la carte de chaleur)`, values });

  // (f) The panels of the screen, from the first on the left to the last on the right.
  let panels: Survey['panels'] = null;
  if (main) {
    let boxes = [...main.querySelectorAll('.panel')].filter((p) => vis(p) && p.getBoundingClientRect().width > 60 && p.getBoundingClientRect().height > 30);
    if (!boxes.length) boxes = [...main.children].filter((p) => vis(p) && p.getBoundingClientRect().height > 30);
    if (boxes.length) {
      const rects = boxes.map((b) => b.getBoundingClientRect());
      panels = { left: Math.min(...rects.map((r) => r.left)), right: Math.max(...rects.map((r) => r.right)), count: boxes.length };
    }
  }

  return { page: { scrollWidth: document.documentElement.scrollWidth, clientWidth: vw, culprits }, sticking, wraps, cuts, texts, columns, groups, panels, viewport: vw };
}

/** The screens of the catalogue that legitimately have no Screen, and why: the only ones the control (h) lets by. */
const WITHOUT_SCREEN = new Map<string, string>([
  ['login', 'the page of sign-in is drawn before any session, outside the frame (no menu, no header, no side panel)'],
  ['login-error', 'the page of sign-in after a refused password: the same page, outside the frame'],
]);

/** What the page counts, for the control (h). */
function frameCounts() {
  const n = (sel: string) => document.querySelectorAll(sel).length;
  return {
    screens: n('[data-testid="screen"]'),
    bands: n('[data-testid="menu-band"]'),
    titles: n('main h1'),
    panels: n('[data-testid="side-panel"]'),
    loose: [...document.querySelectorAll('[role="toolbar"]')]
      .filter((b) => !b.closest('[data-testid="screen"] .entete'))
      .map((b) => b.getAttribute('data-testid') || b.getAttribute('aria-label') || 'toolbar'),
  };
}

/** The controls (a) to (h) on the page as it is: what they find, the blocking ones first. `name` is the name of the screen of the catalogue. */
export async function runChecks(page: Page, taken: { name: string; width: number; theme: string }): Promise<Found[]> {
  const s = await page.evaluate(survey, QTY_SOURCE);
  const found: Found[] = [];
  const add = (f: Item[], control: string, severity: Found['severity']) => {
    for (const x of f.slice(0, PER_CONTROL)) found.push({ ...x, control, severity });
    if (f.length > PER_CONTROL) found.push({ control, severity, message: `… and ${f.length - PER_CONTROL} more of this control on this page (the first ${PER_CONTROL} are listed)` });
  };

  // (a)
  const overflow: Item[] = [];
  if (s.page.scrollWidth > s.page.clientWidth + 1) {
    overflow.push({ target: s.page.culprits.join(' ; ') || undefined, message: `the page scrolls sideways: ${s.page.scrollWidth} px of content for a window of ${s.page.clientWidth} px` });
  }
  for (const e of s.sticking) overflow.push({ target: e.sel, message: `comes out of ${e.panel} by ${e.over} px` });
  add(overflow, 'overflow', 'bloquant');

  // (b)
  add(
    s.wraps.filter((w) => !w.soft).map((w) => ({ target: w.sel, message: w.what })),
    'wrap',
    'bloquant',
  );
  add(
    s.wraps.filter((w) => w.soft).map((w) => ({ target: w.sel, message: w.what })),
    'wrap',
    'à trier',
  );

  // (c)
  add(
    s.cuts.map((c) => ({ target: c.sel, message: `« ${c.text} » is cut (${c.need} px for ${c.have} px) and nothing says the rest` })),
    'cut',
    'à trier',
  );

  // (d)
  const known = englishValues();
  const said: Item[] = [];
  const raw: Item[] = [];
  for (const { text, sel } of s.texts) {
    if (known.has(text)) said.push({ target: sel, message: `« ${text.slice(0, 80)} » is the English of the dictionary on a French screen` });
    for (const [re, name] of RAW_ERRORS) {
      const m = re.exec(text);
      if (!m || (name === 'Kafka code' && KAFKA_NAMES.has(m[0]))) continue;
      raw.push({ target: sel, message: `${name}: « ${text.slice(0, 100)} »` });
      break;
    }
  }
  add(said, 'english', 'à trier');
  add(raw, 'raw-error', 'à trier');

  // (e)
  const units: Item[] = [];
  for (const c of s.columns) for (const u of unevenUnits(c.values)) units.push({ target: `${c.sel} colonne ${c.col}${c.header ? ` « ${c.header} »` : ''}`, message: `units differ in the column — ${u}` });
  for (const g of s.groups) for (const u of unevenUnits(g.values)) units.push({ target: g.sel, message: `units differ — ${u}` });
  const all = s.texts.map((t) => t.text).join('\n');
  const binary = BINARY.exec(all);
  const decimal = DECIMAL.exec(all);
  if (binary && decimal) units.push({ message: `binary units (« ${binary[0]} ») and decimal ones (« ${decimal[0].trim()} ») on the same screen` });
  add(units, 'units', 'à trier');

  // (f)
  if ((taken.width === 2560 || taken.width === 3840) && taken.theme === 'light' && s.panels) {
    const share = (s.panels.right - s.panels.left) / s.viewport;
    if (share < FILLED) {
      found.push({ control: 'empty', severity: 'à trier', message: `the panels (${s.panels.count}) cover ${Math.round(share * 100)} % of the width (${Math.round(s.panels.right - s.panels.left)} px of ${s.viewport} px), under ${FILLED * 100} %` });
    }
  }

  // (g) Twice, 700 ms apart, and what stays: the nodes of the Flux glide to their place when a reading is renewed.
  const first = await page.evaluate(overlapping);
  await page.waitForTimeout(700);
  const again = new Set((await page.evaluate(overlapping)).map((o) => `${o.a}|${o.b}`));
  add(
    first.filter((o) => again.has(`${o.a}|${o.b}`)).map((o) => ({ target: o.where, message: `${o.a} covers ${o.b}` })),
    'overlap',
    'à trier',
  );

  // (h) One Screen a screen, and its parts once each (the exclusions are named and justified in WITHOUT_SCREEN).
  if (!WITHOUT_SCREEN.has(taken.name)) {
    const c = await page.evaluate(frameCounts);
    const frame: Item[] = [];
    if (c.screens !== 1) frame.push({ target: '[data-testid="screen"]', message: `${c.screens} Screen on the page, one expected` });
    if (c.bands > 1) frame.push({ target: '[data-testid="menu-band"]', message: `${c.bands} lines 2 on the page, one at most` });
    if (c.titles !== 1) frame.push({ target: 'main h1', message: `${c.titles} h1 in main, one expected` });
    if (c.panels !== 1) frame.push({ target: '[data-testid="side-panel"]', message: `${c.panels} side panels, one expected` });
    for (const l of c.loose) frame.push({ target: `[role=toolbar] ${l}`, message: 'a toolbar out of the header of the Screen' });
    add(frame, 'frame', 'bloquant');
  }
  return found;
}

// ------------------------------------------------------------------------------------------------------------------------------
// The shortcuts (step 3).

/** The pages of the application a ↗ link opens, once each over the whole pass: the first test that meets an address follows it. */
export function claimer(parts: string): (href: string) => boolean {
  // The workers of one run share their parent: its pid names the run, so that the claims of an earlier run do not count.
  const dir = join(parts, 'liens', String(process.ppid));
  mkdirSync(dir, { recursive: true });
  return (href) => {
    try {
      writeFileSync(join(dir, createHash('sha1').update(href).digest('hex')), href, { flag: 'wx' });
      return true;
    } catch {
      return false;
    }
  };
}

interface Link {
  href: string;
  label: string;
  row: string;
}

/** The links of the page whose text or name ends with ↗, and the entries « Ouvrir » of the menus of the objects (no ↗ there), once per address. */
async function shortcutLinks(page: Page): Promise<Link[]> {
  return page.evaluate(() => {
    const seen = new Set<string>();
    const found: Link[] = [];
    // The address as the browser resolves it: the `href` of an anchor drawn in an SVG is not a string.
    for (const a of document.querySelectorAll<Element>('a[href]')) {
      const href = new URL(a.getAttribute('href') ?? '', location.href).href;
      const label = [a.textContent ?? '', a.getAttribute('aria-label') ?? ''].map((s) => s.replace(/\s+/g, ' ').trim());
      // An entry « Ouvrir » is read by its address, the menu closed: it is not drawn then, so it is not asked to be visible.
      const entry = !!a.closest('[data-menu="open"]');
      if (!(entry || label.some((s) => s.endsWith('↗'))) || seen.has(href)) continue;
      const r = a.getBoundingClientRect();
      if (!entry && (r.width <= 0 || r.height <= 0 || !a.checkVisibility({ visibilityProperty: true }))) continue;
      // The entry of a menu is counted only when its object is on the screen (its « Autres actions ▾ » is drawn).
      if (entry && !(a.closest('[data-menu-owner]')?.querySelector('[data-menu-more]') as HTMLElement | null)?.checkVisibility({ visibilityProperty: true })) continue;
      seen.add(href);
      const row = a.closest('tr, li, [data-testid]');
      found.push({ href, label: label[1] || label[0], row: (row?.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, 80) });
    }
    return found;
  });
}

/** The name of the object an address is about: the topic, the group, the machine, the application of its path or of its parameters. */
function objectOf(href: string): string | undefined {
  const url = new URL(href);
  for (const key of ['topic', 'group', 'machine', 'app', 'rack']) {
    const v = url.searchParams.get(key);
    if (v && v.length >= 3) return v;
  }
  const path = url.pathname.split('/').map((p) => decodeURIComponent(p));
  for (const marker of ['t', 'g', 'm', 'rack', 'streams']) {
    const i = path.indexOf(marker);
    if (i >= 2 && path[i + 1] && path[i + 1].length >= 3) return path[i + 1];
  }
  return undefined;
}

/**
 * Follows the ↗ links of the page in another page of the same session (they are only read): the page of arrival must load with no
 * banner of error and no "introuvable", and say the name of the object the link starts from (the one of the address; when it has none, the
 * state of the page is all that is checked).
 */
export async function followShortcuts(page: Page, context: BrowserContext, claim: (href: string) => boolean): Promise<Found[]> {
  const found: Found[] = [];
  const origin = new URL(page.url()).origin;
  const started = Date.now();
  let followed = 0;
  const links = (await shortcutLinks(page)).filter((l) => l.href.startsWith(origin));
  const target = await context.newPage();
  await target.setViewportSize(page.viewportSize() ?? { width: 1920, height: 1080 });
  try {
    for (const link of links) {
      if (followed >= LINKS_PER_SCREEN || Date.now() - started > LINKS_BUDGET_MS) {
        found.push({ control: 'shortcut', severity: 'à trier', message: `${links.length} ↗ links on this screen, ${followed} followed (limit of ${LINKS_PER_SCREEN} links or ${LINKS_BUDGET_MS / 1000} s)` });
        break;
      }
      // The address is taken only when it is about to be followed: the one a screen leaves because of its limit stays free for another.
      if (!claim(link.href)) continue;
      followed++;
      const what = `${link.label || '↗'}${link.row ? ` (${link.row})` : ''} → ${link.href.slice(origin.length)}`;
      try {
        const response = await target.goto(link.href);
        await target.locator('main').first().waitFor({ state: 'visible', timeout: 15_000 });
        await target
          .waitForFunction(() => !document.querySelector('[aria-busy="true"]') && !document.body.innerText.split('\n').some((l) => l.trim() === 'Chargement…'), undefined, { timeout: 10_000 })
          .catch(() => undefined);
        await target.waitForTimeout(400);
        const arrival = await target.evaluate(() => {
          const main = document.querySelector('main') as HTMLElement | null;
          const text = `${document.querySelector('header')?.textContent ?? ''} ${main?.innerText ?? ''}`.replace(/\s+/g, ' ');
          const alert = [...document.querySelectorAll('main [role="alert"], main .banner.bad')].find((e) => e.getBoundingClientRect().height > 0);
          return { text, alert: alert ? (alert.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, 100) : '', lead: (main?.innerText ?? '').replace(/\s+/g, ' ').slice(0, 300) };
        });
        const problems: string[] = [];
        if (response && response.status() >= 400) problems.push(`status ${response.status()}`);
        if (/introuvable|not found/i.test(arrival.lead)) problems.push('« introuvable » on the page');
        if (arrival.alert) problems.push(`banner: « ${arrival.alert} »`);
        if (/^\s*Erreur\s:/m.test(arrival.lead)) problems.push('an error is written at the top of the page');
        const name = objectOf(link.href);
        if (name && !arrival.text.toLowerCase().includes(name.toLowerCase())) problems.push(`the page does not name « ${name} »`);
        if (problems.length) found.push({ control: 'shortcut', severity: 'à trier', target: what, message: problems.join('; ') });
      } catch (e) {
        found.push({ control: 'shortcut', severity: 'à trier', target: what, message: `did not load: ${String(e).split('\n')[0]}` });
      }
    }
  } finally {
    await target.close();
  }
  return found;
}
