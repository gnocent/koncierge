// The settings of a connector as a person types them in JSON: one flat object, every value text.
// Connect takes text only; a number or a boolean typed as such is taken as written, anything
// nested is refused, naming the key.

export type Parsed = { ok: Record<string, string> } | { bad: 'syntax' | 'object' | 'flat'; key?: string };

export function parseSettings(text: string): Parsed {
  if (!text.trim()) return { ok: {} };
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch {
    return { bad: 'syntax' };
  }
  if (v === null || typeof v !== 'object' || Array.isArray(v)) return { bad: 'object' };
  const out: Record<string, string> = {};
  for (const [k, x] of Object.entries(v)) {
    if (typeof x === 'string') out[k] = x;
    else if (typeof x === 'number' || typeof x === 'boolean') out[k] = String(x);
    else return { bad: 'flat', key: k };
  }
  return { ok: out };
}

/** The settings as the JSON that is edited: sorted by key, one per line. */
export const settingsText = (settings: Record<string, string>): string =>
  JSON.stringify(Object.fromEntries(Object.entries(settings).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))), null, 2);

/**
 * A setting whose value is a secret, by what a name says or the type. The server says more (`secret` of a
 * field, `secrets` of a plan): it also knows the names that the configuration of the cluster gives as secrets
 * (`secret_settings`). This test stays beside what the server says, so that nothing a name gives away shows
 * before the server has spoken, or in a call whose plan is older than what was typed.
 */
export const secretField = (name: string, type: string): boolean => type === 'PASSWORD' || /password|passwd|pwd|secret|token|credential|jaas/i.test(name);

/** The reason of Connect for each setting that the plan of a connector refuses, by name: the blockers `invalid_setting` carry `name: reason`. */
export function settingErrors(blockers: { code: string; detail?: string }[] | undefined): Record<string, string> {
  const out: Record<string, string> = {};
  for (const n of blockers ?? []) {
    const i = n.code === 'invalid_setting' ? (n.detail ?? '').indexOf(': ') : -1;
    if (i > 0) out[n.detail!.slice(0, i)] = n.detail!.slice(i + 2);
  }
  return out;
}
