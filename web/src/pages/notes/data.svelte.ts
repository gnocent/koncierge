// What the Notes screen reads: the board of the cluster, every minute and at once after a note is written.
import { api } from '../../lib/api';
import type { NotesBoard } from '../../lib/api/flow';
import { Poll } from '../../lib/poll.svelte';
import { readDate } from './address';

const EVERY_MS = 60_000;

export class NotesData {
  readonly poll = new Poll();
  board = $state.raw<NotesBoard | null>(null);
  /** When the board was last read, ms: the ages written on it are counted from then. */
  readAt = $state(0);
  private of = '';

  /** Returns what stops the readings. A search keeps the last board until its own has come; a past date is read once. */
  start(cluster: string, at: number | undefined, q: string, register: (p: Poll) => void): () => void {
    const of = `${cluster} ${at ?? ''}`;
    if (of !== this.of) this.board = null;
    this.of = of;
    register(this.poll);
    this.poll.start(
      async (signal) => {
        const r = await api.notesBoard(cluster, q, at, signal);
        if (signal.aborted) return;
        this.board = r;
        this.readAt = readDate(at, Date.now());
      },
      at === undefined,
      EVERY_MS,
    );
    return () => this.poll.stop();
  }
}
