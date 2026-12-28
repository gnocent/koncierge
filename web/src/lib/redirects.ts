// The redirections of the tree: an old address that leads to the screen where its content now lives. Pure TypeScript: the router applies the result.
import { match } from './routes.ts';
import { conditionsMet, ecrans, hrefOf, type Ecran } from './tree/index.ts';

/** The address an address is redirected to, or null when it stays. The query keeps what the old address did not decide (the date, the window); the conditions of the rule are taken off. One step only, so a table that loops cannot loop. `lines` is the table, replaceable by a test. */
export function redirected(path: string, search: string, lines: Ecran[] = ecrans): string | null {
  const r = match(path);
  if (r.name === 'notfound') return null;
  const query = new URLSearchParams(search);
  const seen = { get: (k: string) => query.get(k) ?? r.params[k] ?? null, has: (k: string) => query.has(k) || k in r.params };
  for (const e of lines) {
    for (const old of e.redirige) {
      if (old.route !== r.name || conditionsMet(old.quand ?? {}, seen) < 0) continue;
      // A parameter of the path of the screen that the old address carried in its query (`connect`, `connector`) fills the path and leaves the query; one missing keeps the address.
      const rest = new URLSearchParams(search);
      const params = { ...r.params };
      const named = [...e.chemin.matchAll(/:(\w+)/g)].map((m) => m[1]).filter((k) => k !== 'cluster' && !(k in params));
      if (named.some((k) => !rest.get(k))) continue;
      for (const k of named) {
        params[k] = rest.get(k) as string;
        rest.delete(k);
      }
      const to = new URL(hrefOf(e, r.params.cluster ?? '', params), 'http://x');
      for (const k of Object.keys(old.quand ?? {})) rest.delete(k);
      for (const [k, v] of to.searchParams) rest.set(k, v);
      // A value that names a parameter of the old address between braces takes its value, and the parameter leaves the address.
      const asked = new URLSearchParams(search);
      for (const [k, raw] of Object.entries(old.vers ?? {})) {
        const v = raw.replace(/\{(\w+)\}/g, (_, n: string) => {
          rest.delete(n);
          return asked.get(n) ?? '';
        });
        if (k in (old.quand ?? {}) || (k === 'view' && 'tab' in (old.quand ?? {})) || !rest.has(k)) rest.set(k, v);
      }
      const q = rest.toString();
      return to.pathname + (q ? `?${q}` : '');
    }
  }
  return null;
}
