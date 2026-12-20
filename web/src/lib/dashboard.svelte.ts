// The state shared by the dashboard page and the header (the star): the scopes where the person has blocks and, per scope, whether Undo is
// still available. `refreshDashboard` is called after every write so that the star appears with the first block, without a reload.
import { dashboardApi } from './api/dashboard';

/** `scopes`: cluster ids, "" for the global dashboard. `noUndo`: scopes whose last Undo said 409 nothing_to_undo, until the next write. */
export const dashboard = $state<{ scopes: string[]; noUndo: string[] }>({ scopes: [], noUndo: [] });

/** The scope key of a page scope: "global" is "" on the wire. */
export const scopeKey = (scope: string) => (scope === 'global' ? '' : scope);

/** Reads the scopes again (silent on failure: the star simply stays as it was). */
export async function refreshDashboard(): Promise<void> {
  try {
    dashboard.scopes = await dashboardApi.dashboardScopes();
  } catch {
    /* keep the last known scopes */
  }
}

/** Whether the person has blocks in this scope ("" = global). */
export const hasDashboard = (scope: string) => dashboard.scopes.includes(scope);

export const canUndo = (scope: string) => !dashboard.noUndo.includes(scope);

export function setCannotUndo(scope: string) {
  if (!dashboard.noUndo.includes(scope)) dashboard.noUndo = [...dashboard.noUndo, scope];
}

/** To call after each write of a scope: Undo is available again and the scopes are read again. */
export function wrote(scope: string): Promise<void> {
  dashboard.noUndo = dashboard.noUndo.filter((s) => s !== scope);
  return refreshDashboard();
}

/** The last write the assistant made to a dashboard, while it answers: `n` grows with each event so the page can react to each one. */
export const live = $state<{ value: { scope: string; block: string; n: number } | null }>({ value: null });

let lives = 0;

/** An assistant `dashboard` event: kept for the page, and the star and Undo are told of the write. */
export function onLive(ev: { scope: string; block: string }): void {
  live.value = { scope: ev.scope, block: ev.block, n: ++lives };
  void wrote(ev.scope);
}

/** The answer is over: a board opened later highlights nothing. */
export function endLive(): void {
  live.value = null;
}
