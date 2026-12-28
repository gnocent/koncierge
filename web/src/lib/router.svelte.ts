// Minimal router on the History API. Every screen state that matters
// (cluster, date, view, filters) lives in the URL: permalinks.

import { tick } from 'svelte';
import { redirected } from './redirects';
import { depths, match, type Route } from './routes';

export type { Route };

/** Whether a path is that of a screen: a link of the assistant to anything else would lead nowhere. */
export const isScreen = (path: string) => !['notfound', 'login'].includes(match(path).name);

function depth(path: string): number {
  const r = match(path);
  return (depths[r.name] ?? 1) + (r.name === 'group' && r.params.topic ? 1 : 0);
}

/** The address of the reading of a topic by a group, under the group. */
export const crossing = (cluster: string, group: string, topic: string) => `/c/${enc(cluster)}/g/${enc(group)}/t/${enc(topic)}`;

class Router {
  path = $state(location.pathname);
  search = $state(location.search);
  route = $derived(match(this.path));
  query = $derived(new URLSearchParams(this.search));

  constructor() {
    // An old address that the table redirects is replaced on arrival.
    this.redirect();
    this.sync();
    addEventListener('popstate', () => this.transition(location.pathname, () => { this.redirect(); this.sync(); }));
    // Same-origin links navigate without reloading the page.
    document.addEventListener('click', (e) => {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const a = (e.target as Element).closest?.('a');
      // Read as attributes: on a link drawn in SVG, `href` and `target` are objects, not strings.
      const href = a?.getAttribute('href');
      if (!a || !href || a.getAttribute('target') || a.hasAttribute('download')) return;
      const url = new URL(href, location.href);
      if (url.origin !== location.origin || url.pathname.startsWith('/api/')) return;
      e.preventDefault();
      this.go(url.pathname + url.search, false, a.closest('main') ? a : undefined);
    });
  }

  /** Replaces the current address by its redirection, keeping the fragment: no entry added to the history. */
  private redirect() {
    const to = redirected(location.pathname, location.search);
    if (to) history.replaceState(null, '', to + location.hash);
  }

  private sync() {
    this.path = location.pathname;
    this.search = location.search;
  }

  /** Navigates; source is the link that was clicked, when there is one. */
  /** Resolved once the address is the new one: a change of screen may be drawn on the next frame only (a view transition). */
  go(href: string, replace = false, source?: HTMLElement): Promise<void> {
    const u = new URL(href, location.origin);
    const to = redirected(u.pathname, u.search);
    if (to) href = to + u.hash; // the table sends an old address to its new place
    const next = new URL(href, location.origin);
    // A choice in the screen in view (a line, an axis, a date) is made where the reader stands: only another screen starts from its top.
    // `block`: under way or history of the operations; `mode`: read or produce; `subject`: one schema or their list.
    const screen = (path: string, q: URLSearchParams) => [path, ...['tab', 'view', 'pane', 'block', 'mode', 'subject'].map((k) => q.get(k) ?? '')].join('|');
    const other = screen(next.pathname, next.searchParams) !== screen(location.pathname, new URLSearchParams(location.search));
    return new Promise((there) =>
      this.transition(next.pathname, () => {
        if (replace) history.replaceState(null, '', href);
        else history.pushState(null, '', href);
        this.sync();
        if (!replace && other) scrollTo(0, 0);
        there();
      }, source),
    );
  }

  // Changing screen says where one goes: going down the hierarchy zooms in,
  // going up zooms out, and the clicked link becomes the title of the screen
  // it opens. Done by the browser (View Transitions); a change of date or
  // filter keeps the same path and is never animated here.
  private transition(toPath: string, apply: () => void, source?: HTMLElement) {
    const doc = document as Document & { startViewTransition?: (cb: () => Promise<void>) => { ready: Promise<void>; finished: Promise<void> } };
    const delta = depth(toPath) - depth(this.path);
    if (toPath === this.path || !doc.startViewTransition || matchMedia('(prefers-reduced-motion: reduce)').matches) {
      apply();
      return;
    }
    const root = document.documentElement;
    root.dataset.nav = delta > 0 ? 'down' : delta < 0 ? 'up' : 'same';
    const hero = delta > 0 ? source : undefined;
    if (hero) hero.style.viewTransitionName = 'hero';
    let title: HTMLElement | null = null;
    const tr = doc.startViewTransition(async () => {
      if (hero) hero.style.viewTransitionName = '';
      apply();
      await tick();
      title = hero ? document.querySelector<HTMLElement>('main h1') : null;
      if (title) title.style.viewTransitionName = 'hero';
    });
    tr.ready.catch(() => {}); // another navigation came before it was drawn
    tr.finished
      .catch(() => {})
      .then(() => {
        if (title) title.style.viewTransitionName = '';
        delete root.dataset.nav;
      });
  }

  /** Updates query parameters of the current URL (null removes one). */
  set(params: Record<string, string | number | null | undefined>, replace = true) {
    const q = new URLSearchParams(this.search);
    for (const [k, v] of Object.entries(params)) {
      if (v === null || v === undefined || v === '') q.delete(k);
      else q.set(k, String(v));
    }
    const s = q.toString();
    this.go(this.path + (s ? `?${s}` : ''), replace);
  }

  num(name: string): number | undefined {
    const v = this.query.get(name);
    if (v === null || v === '') return undefined;
    const n = Number(v);
    return Number.isFinite(n) ? n : undefined;
  }
}

export const router = new Router();

/** Builds an application URL. */
export function href(path: string, params: Record<string, string | number | undefined | null> = {}): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') q.set(k, String(v));
  }
  const s = q.toString();
  return path + (s ? `?${s}` : '');
}

export const enc = encodeURIComponent;
