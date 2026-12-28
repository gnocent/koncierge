// The words the tests of the alerts give to the pure pieces, in French, and the preferences they read.
import { registerHooks } from 'node:module';

// The client of the API cannot be read by node: only its error class is named.
const API = "data:text/javascript,export class ApiError extends Error {}";
const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (specifier === './api' && context.parentURL?.endsWith('/lib/alerts.ts')) return { url: API, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const alerts = await import('../src/lib/i18n/alerts.ts');
const flow = await import('../src/lib/i18n/flow.ts');
const now = await import('../src/lib/i18n/alertsNow.ts');
const past = await import('../src/lib/i18n/alertsPast.ts');
const catalogue = { ...alerts.fr, ...flow.fr, ...now.fr, ...past.fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
export const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
export const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
