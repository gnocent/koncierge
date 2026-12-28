// What makes a group of the drawing a thing one chooses, by the pointer or the keyboard.
export const pickable = (label: string, on: boolean, run: () => void) => ({
  role: 'button',
  tabindex: 0,
  'aria-label': label,
  'aria-pressed': on,
  style: 'cursor: pointer',
  onclick: run,
  onkeydown: (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    run();
  },
});
