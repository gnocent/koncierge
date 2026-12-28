// The clicks of a drawing where a second one goes on: the first chooses (`lu`), the second shows the thing alone, or opens its page where
// the view has nothing to narrow and the menu of the screen holds that page (`objectPage.ts`). Escape and a click in the empty take the
// choice back, a second Escape the narrowing. The addresses of each screen are in zoomOn.ts.
import { t } from './i18n';
import { keep } from './links';
import { menuOuvert } from './menu';
import { pageOf, type Page } from './objectPage';
import { router } from './router.svelte';
import { escapes, inVoid, pressOn } from './zoomOn';

type Query = URLSearchParams;

/** What a second click on the chosen thing does, for its magnifying glass: its name, and whether its page opens in place of a narrower view. */
export interface Next {
  name: string;
  open?: boolean;
}

/** The words of that glass. */
export const nextSaid = (n: Next) => t(n.open ? 'again.go' : 'again.again', { name: n.name });
/** The same, said after the name of the thing to who does not see the glass. */
export const nextNamed = (n: Next, label: string) => t(n.open ? 'again.goable' : 'again.openable', { name: label });

/** Opens the page of a thing: the date and the window go along, the rest of the address stays behind. */
export const openPage = (p: Page) => router.go(keep(p.path, p.query));

export function again(o: {
  /** The query narrowed to the thing; null when the view cannot be, or is already. */
  narrow: (q: Query, lu: string) => string | null;
  /** The query without its last narrowing; null when there is none. */
  widen: (q: Query) => string | null;
  /** The parameters that hold the choice, when the screen does not write it in `lu`: the first one is set, all are taken off. */
  params?: string[];
  /** Where parameters are not enough: how the choice is read, made and taken back. */
  chosen?: () => string | null | undefined;
  choose?: (id: string) => void;
  close?: () => void;
  /** The thing behind a choice, `<kind>:<name>`, where the address writes it otherwise (a bare number for a broker). */
  thing?: (chosen: string) => string;
}) {
  const params = o.params ?? ['lu'];
  const chosen = o.chosen ?? (() => params.map((p) => router.query.get(p)).find((v) => v !== null) ?? null);
  // A step of the history, so that « Back » undoes one narrowing.
  const go = (query: string) => router.go(query ? `${router.path}?${query}` : router.path);
  const close = o.close ?? (() => router.set(Object.fromEntries(params.map((p) => [p, null]))));
  const choose = o.choose ?? ((lu: string) => router.set({ [params[0]]: lu }));
  const page = (lu: string) => pageOf(router.path, router.query, o.thing?.(lu) ?? lu);
  const leads = (lu: string): 'filter' | 'open' | null => (o.narrow(router.query, lu) !== null ? 'filter' : page(lu) !== null ? 'open' : null);
  // The click that has just been for a thing: going up to the sheet, it is not one in the empty, whatever it fell on.
  let taken: Event | undefined;
  return {
    /** A click, Enter or Space on a thing, `lu` as the address writes it. */
    pick(lu: string) {
      taken = window.event;
      const to = o.narrow(router.query, lu);
      const own = page(lu);
      const act = pressOn(lu, chosen(), to, own && own.path);
      if (act === 'choose') choose(lu);
      else if (act === 'filter') go(to!);
      else if (act === 'open') openPage(own!);
    },
    close,
    /** For `svelte:window`. */
    escape(e: KeyboardEvent) {
      if (!escapes(e) || menuOuvert()) return;
      if (chosen()) return close();
      const to = o.widen(router.query);
      if (to !== null) go(to);
    },
    /** For the sheet around the drawing. */
    outside(e: Event) {
      if (e !== taken && chosen() && inVoid(e)) close();
    },
    /** Whether a second click on this thing goes on: the magnifying glass. */
    opens: (lu: string) => chosen() === lu && leads(lu) !== null,
    /** What that second click does, under this name; undefined when the thing is not chosen or leads nowhere. */
    next(lu: string, name: string): Next | undefined {
      const to = chosen() === lu ? leads(lu) : null;
      return to === null ? undefined : { name, open: to === 'open' };
    },
  };
}
