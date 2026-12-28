// Many things to choose in one drawing are one stop of the Tab key; the arrows, Home and End go from one to the next.
import type { Action } from 'svelte/action';

const CHOICES = '[role="button"]';

/** `shown`: what is drawn, so that the stop is found again when it changes. The stop is the last one focused, else the one chosen, else the last. */
export const arrows: Action<SVGElement | HTMLElement, unknown> = (node) => {
  const all = () => [...node.querySelectorAll<SVGElement | HTMLElement>(CHOICES)];
  let stop: Element | null = null;

  function settle() {
    const l = all();
    const at = l.find((v) => v === stop) ?? l.find((v) => v.getAttribute('aria-pressed') === 'true') ?? l.at(-1);
    for (const v of l) v.setAttribute('tabindex', v === at ? '0' : '-1');
  }
  function focused(e: Event) {
    const to = (e.target as Element).closest(CHOICES);
    if (!to || to === stop) return;
    stop = to;
    settle();
  }
  function key(e: Event) {
    const { key: k } = e as KeyboardEvent;
    const l = all(), i = l.indexOf(document.activeElement as SVGElement);
    const to = { ArrowRight: i + 1, ArrowDown: i + 1, ArrowLeft: i - 1, ArrowUp: i - 1, Home: 0, End: l.length - 1 }[k];
    if (i < 0 || to === undefined) return;
    e.preventDefault();
    l[Math.max(0, Math.min(l.length - 1, to))].focus();
  }

  settle();
  node.addEventListener('focusin', focused);
  node.addEventListener('keydown', key);
  return {
    update: settle,
    destroy() {
      node.removeEventListener('focusin', focused);
      node.removeEventListener('keydown', key);
    },
  };
};
