import type { Way } from '../../lib/ways';

/** A way out that opens beside: leaving the settings would drop the drafts. */
export const newTab = (href: string): Way => ({
  href,
  onclick: (e?: Event) => {
    e?.preventDefault();
    window.open(href, '_blank', 'noopener');
  },
});
