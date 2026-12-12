// Replay between two dates: about thirty images of about 700 ms each. An
// image lasts as long as its reading takes, never less: on a slow cluster the
// replay slows down instead of skipping images, and the last known view stays
// on screen in the meantime.

const FRAMES = 30;
const FRAME_MS = 700;

export type PlayState = 'stopped' | 'playing' | 'paused';

export class Player {
  state = $state<PlayState>('stopped');
  frame = $state(0);
  total = $state(0);

  private frames: number[] = [];
  private toLive = false;
  private run = 0;

  /** show displays a date and resolves when its reading has arrived; undefined is live. */
  constructor(private show: (at: number | undefined) => Promise<void>) {}

  /** Plays [from, to]; toLive returns to the direct at the end. */
  start(from: number, to: number, toLive: boolean) {
    this.frames = Array.from({ length: FRAMES }, (_, i) => Math.round(from + ((to - from) * i) / (FRAMES - 1)));
    this.toLive = toLive;
    this.frame = 0;
    this.total = FRAMES;
    this.state = 'playing';
    void this.loop(++this.run);
  }

  pause() {
    if (this.state !== 'playing') return;
    this.state = 'paused';
    this.run++;
  }

  resume() {
    if (this.state !== 'paused') return;
    this.state = 'playing';
    void this.loop(++this.run);
  }

  stop() {
    this.state = 'stopped';
    this.run++;
  }

  private async loop(run: number) {
    while (this.frame < this.frames.length) {
      const begun = performance.now();
      await this.show(this.frames[this.frame]);
      if (run !== this.run) return;
      const left = FRAME_MS - (performance.now() - begun);
      if (left > 0) await new Promise((r) => setTimeout(r, left));
      if (run !== this.run) return;
      this.frame++;
    }
    this.state = 'stopped';
    if (this.toLive) await this.show(undefined);
  }
}
