// What the panel of a section shares with the page: the detail it puts in the right column, and the clusters as they run.
import type { Snippet } from 'svelte';
import type { Seen } from './adviceLimits';
import type { Shown } from './adviceDefaults';

class Held {
  side = $state.raw<Snippet | undefined>();
  running = $state.raw<unknown>();
  /** The button beside the title of a drawing, its signs at the foot of the card, what it read for the advice. */
  tool = $state.raw<Snippet | undefined>();
  signs = $state.raw<{ signe: Snippet; texte: string }[]>([]);
  seen = $state.raw<Seen | undefined>();
  /** The panel open, for « Que faire ? ». */
  said = $state.raw<Shown | null>(null);
  /** The draft of the form that is open. */
  draft = $state.raw<{ conflict: boolean; errors: number; weaker: boolean; how: 'hot' | 'partial' | 'restart' } | undefined>();
  /** The cluster chosen among the boxes. */
  chosen = $state.raw<string | undefined>();
  /** What the panel puts beside its views, and on the line of the legend of the card. */
  tools = $state.raw<Snippet | undefined>();
  foot = $state.raw<Snippet | undefined>();
  /** The cluster whose form is open: the panel is titled by it. */
  editing = $state.raw<{ name: string; env: string } | undefined>();
  /** The sections that the import being tried would change. */
  trial = $state.raw<number | 'refused' | undefined>();
}
export const panel = new Held();
