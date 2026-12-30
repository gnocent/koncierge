// The interface of the frieze of lanes, shared by Events, Journal, Alerts, Operations and Audit. Dates in ms; texts translated and whole.
import type { Picto } from '../../lib/pictos';

export type LaneKey = 'alerts' | 'events' | 'operations' | 'gestures';
export type Tone = 'bad' | 'warn' | 'info' | 'expected' | 'grey' | 'person' | 'read' | 'refused' | 'off' | 'outside' | 'pending' | 'nobody';
export type Look = 'solid' | 'alone' | 'seen' | 'cancelled' | 'outside'; // plain; closed by itself, hatched; restart only seen, dashed; called off, dashed; made elsewhere, outline
export type Tie = 'established' | 'time' | 'effect' | 'unknown' | 'expected';
export interface Span { from: number; to: number }
export interface Cell { at: number; step: number; n: number; warn?: number; bad?: number; expected?: number; off?: number } // n: everything; what is left of n is normal
export interface Mark { id: string; at: number; to?: number; open?: boolean; tone: Tone; look?: Look; text: string; tight?: string; short?: string; title: string; icon?: Picto; count?: number; group?: { key: string; many: (n: number) => string }; row?: string; tie?: Tie; from?: string; taken?: number; silences?: (Span & { by: string; why: string })[]; note?: boolean; minor?: boolean } // note: a pin; minor: may be counted under the lane
export interface Lane { total: number | null; why?: string; items: Mark[]; cells?: Cell[]; inner?: Cell[] } // cells: outside the frame; inner: the finer ones inside it
export interface Focus extends Span { kind: 'cause' | 'operation' | 'gesture' | 'span'; id: string; at: number; end?: number; icon: Picto; title: string; sub: string; words?: string; back?: string; beyond?: string; tone: Tone; row?: string } // row: where its box stands when not on the brokers, a row of the events or 'alerts'
export interface Effect { id: string; at: number; text: string; short?: string; tone: 'good' | 'warn' | 'unknown'; from?: string }
export interface LanesData extends Span { now: number; past: boolean; gaps: (Span & { ongoing: boolean })[]; focus?: Focus; lanes: Record<LaneKey, Lane>; effects?: Effect[]; expected?: Span & { text: string; short: string; from_id: string } }
export interface TallCtx extends LanesData { x: (ms: number) => number; inside: (ms: number) => boolean; lens: boolean; y: number; h: number; a: number; b: number; x0: number; x1: number; names: number; chosen?: string; pick: (id: string | null) => void; anchor: (id: string, x: number, y: number, h?: number) => () => void; focusAt?: (at: number) => void; zoom?: { id: string; name: string } } // anchor: returns what takes it back, the teardown of the effect that tells it; focusAt: opens another moment, absent where it cannot
export interface GestureRow { key: string; icon: Picto; name: string; total: number; bad: number; /** Without an answer: to check, not known to have gone wrong. */ unsure?: number; items: Mark[]; cells?: Cell[]; usual?: Span[]; blind?: boolean } // usual: bands already cut to the period
export type Panel = { rest?: string } & ({ kind: 'cols'; head: [string, string, string]; cols: { name: string; before: string; after: string; hit: boolean }[] } | { kind: 'rows'; rows: { name: string; before: string; after?: string; state: 'changed' | 'other' | 'refused' | 'same' }[] })
