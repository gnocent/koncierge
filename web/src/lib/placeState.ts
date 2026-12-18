// The state of a rack or of a machine: the level served by the server; the problems that touch it are listed, not judged here. Pure (no clock, no format, no store).
// The text comes through `say`; the keys `phys.place.state.<lost|bad|warn|ok|mute|short>`.
import type { Etat, Niveau } from './frame.svelte';
import type { Issue, ObjectLevel } from './api/home';
import { levelOf } from './level.ts';
import type { PlaceRef, PlaceBroker } from './placeFil.ts';
import type { Say } from './physique/state.ts';

/** The brokers that belong to the object (the rack, or the machine). */
const membersOf = (ref: PlaceRef, brokers: PlaceBroker[]): PlaceBroker[] =>
  brokers.filter((b) => (ref.scope === 'rack' ? b.rack === ref.name : b.machine === ref.name));

/** True when the problem names the object, one of its machines, or one of its brokers. */
export function touches(issue: Pick<Issue, 'focus'>, ref: PlaceRef, brokers: PlaceBroker[]): boolean {
  const f = issue.focus ?? {};
  const mine = membersOf(ref, brokers);
  if (ref.scope === 'rack' && f.rack === ref.name) return true;
  // A machine named by the problem counts when it is the machine itself, or one of the machines of the rack.
  if (f.machine && (ref.scope === 'machine' ? f.machine === ref.name : mine.some((b) => b.machine === f.machine))) return true;
  return !!f.brokers?.some((id) => mine.some((b) => b.id === id));
}

/** The problems that touch the object, and the number of the others. */
export function placeIssues(issues: Issue[], ref: PlaceRef, brokers: PlaceBroker[]): { own: Issue[]; others: number } {
  const own = issues.filter((i) => touches(i, ref, brokers));
  return { own, others: issues.length - own.length };
}

/** The level is the one the server served for the object (never recomputed here); lost says so in the words. The problems only give their count. */
export function placeState(f: { scope: PlaceRef['scope']; lost: boolean; own: Issue[]; level?: ObjectLevel }, say: Say): Etat {
  const niveau: Niveau = f.lost ? 'bad' : levelOf({ level: f.level }).niveau;
  const etat: Etat = { niveau, texte: say(f.lost ? 'phys.place.state.lost' : `phys.place.state.${niveau}`, { scope: f.scope }) };
  // A lost object says so in its pill: the count of its problems is in the column.
  if (f.own.length && !f.lost) etat.court = say('phys.place.state.short', {}, f.own.length);
  return etat;
}
