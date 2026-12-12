// What a person writes on a cluster (v33, lot D4a): an annotation, or a change declared by hand. Pure: the form and its spec share it.
// An annotation says what a person knows and Koncierge cannot see; it never says that one thing caused another.
import type { AnnotationBody } from './api/chronicle';

export const NOTE_NATURES = ['note', 'change'] as const;
export type NoteNature = (typeof NOTE_NATURES)[number];
export const NOTE_SCOPES = ['cluster', 'broker', 'topic', 'group', 'team'] as const;
export type NoteScope = (typeof NOTE_SCOPES)[number];

/** The bounds the server holds (internal/clusters/annotations.go). */
export const NOTE_TEXT_MAX = 500;
export const NOTE_REF_MAX = 64;

export interface NoteDraft {
  nature: NoteNature;
  scope: NoteScope;
  /** The broker number, the topic, the group or the team; empty for the cluster. */
  name: string;
  text: string;
  ref: string;
  /** When: now, or at the date written (a date-time field, on the clock the person chose). */
  when: NoteWhen;
  date: string;
  /** How long: an instant, a few minutes, or until the date written. */
  span: NoteSpan;
  until: string;
}

export const NOTE_WHENS = ['now', 'date'] as const;
export type NoteWhen = (typeof NOTE_WHENS)[number];
export const NOTE_SPANS = ['0', '10', '30', '60', 'until'] as const;
export type NoteSpan = (typeof NOTE_SPANS)[number];

/** What is wrong with a draft, if anything: the field to point at. */
export type NoteFault = 'name' | 'date' | 'until' | 'text' | 'ref' | null;

const chars = (s: string) => [...s].length;

/** The scope that fits the object of the page the form is opened from; the cluster for any other. */
export function scopeOfKind(kind: string): NoteScope {
  return kind === 'broker' || kind === 'topic' || kind === 'group' ? kind : 'cluster';
}

/** A draft for an object, or for the cluster when none is given. */
export function newDraft(object?: { kind: string; name: string }): NoteDraft {
  const scope = object ? scopeOfKind(object.kind) : 'cluster';
  return { nature: 'note', scope, name: scope === 'cluster' ? '' : (object?.name ?? ''), text: '', ref: '', when: 'now', date: '', span: '0', until: '' };
}

/** A change of scope drops the name of the previous one: a topic is not a group. */
export function withScope(d: NoteDraft, scope: NoteScope): NoteDraft {
  return scope === d.scope ? d : { ...d, scope, name: '' };
}

/** The date and the end of a draft, in ms (the end is 0 for an instant); null while a date written is not a whole date or the end is not after it. */
/** Reads a date-time field as ms; NaN when it is not a whole date. The pages give the one of their clock (`localMoment`); alone, the clock of the browser. */
export type ParseField = (value: string) => number;
const browserClock: ParseField = (v) => Date.parse(v);

export function momentOf(d: NoteDraft, now: number, parse: ParseField = browserClock): { from: number; to: number } | { fault: 'date' | 'until' } {
  const from = d.when === 'now' ? now : parse(d.date);
  if (!Number.isFinite(from) || from <= 0) return { fault: 'date' };
  if (d.span === '0') return { from, to: 0 };
  if (d.span !== 'until') return { from, to: from + Number(d.span) * 60_000 };
  const to = parse(d.until);
  return Number.isFinite(to) && to > from ? { from, to } : { fault: 'until' };
}

export function faultOf(d: NoteDraft, now = Date.now(), parse: ParseField = browserClock): NoteFault {
  if (d.scope !== 'cluster' && !d.name.trim()) return 'name';
  if (d.scope === 'broker' && !/^\d+$/.test(d.name.trim())) return 'name';
  const m = momentOf(d, now, parse);
  if ('fault' in m) return m.fault;
  const text = d.text.trim();
  if (!text || chars(text) > NOTE_TEXT_MAX) return 'text';
  if (chars(d.ref.trim()) > NOTE_REF_MAX) return 'ref';
  return null;
}

/** The body the server takes, for a date (ms) and an end (0: an instant). `updated` is the stamp read, for a change. */
export function noteBody(d: NoteDraft, from: number, to = 0, updated?: number): AnnotationBody {
  const body: AnnotationBody = { nature: d.nature, scope: d.scope, name: d.scope === 'cluster' ? '' : d.name.trim(), from, to, text: d.text.trim(), ref: d.ref.trim() };
  if (updated) body.updated = updated;
  return body;
}

/** The phrase (a key of the dictionary) that says why the server refused, by its status and its message; the codes it knows each have their own, any other the general one. */
export function refusalOf(status: number, message: string): { key: string; n?: number } {
  if (status === 403) return { key: 'note.forbidden' };
  if (status === 404) return { key: 'note.gone.one' };
  if (status === 409) return { key: 'note.conflict' };
  if (status === 400) {
    const m = message.toLowerCase();
    if (m.startsWith('a date')) return { key: 'note.err.until' };
    if (m.includes('text')) return { key: 'note.err.text', n: NOTE_TEXT_MAX };
    if (m.includes('reference')) return { key: 'note.err.ref', n: NOTE_REF_MAX };
    if (m.includes('name') || m.includes('broker') || m.includes('team') || m.includes('cluster')) return { key: 'note.err.name' };
  }
  return { key: 'note.failed' };
}

/** The draft that an address asks for (`annotate=1&nature=&scope=&name=&from=&to=&text=&ref=`, the link that the assistant prepares), or null when it asks for none.
 * Anything the form does not know is left out, so that the person corrects it there; nothing is written before their click. `fmt` writes a date as the field does. */
export function draftOfAddress(q: URLSearchParams, fmt: (ms: number) => string): NoteDraft | null {
  if (q.get('annotate') !== '1') return null;
  const nature = q.get('nature') === 'change' ? 'change' : 'note';
  const sc = q.get('scope') ?? '';
  const scope = (NOTE_SCOPES as readonly string[]).includes(sc) ? (sc as NoteScope) : 'cluster';
  const from = Number(q.get('from'));
  const to = Number(q.get('to'));
  const d = newDraft();
  return {
    ...d,
    nature,
    scope,
    name: scope === 'cluster' ? '' : (q.get('name') ?? ''),
    text: (q.get('text') ?? '').slice(0, NOTE_TEXT_MAX),
    ref: q.get('ref') ?? '',
    when: from > 0 ? 'date' : 'now',
    date: from > 0 ? fmt(from) : '',
    span: to > from && from > 0 ? 'until' : '0',
    until: to > from && from > 0 ? fmt(to) : '',
  };
}
