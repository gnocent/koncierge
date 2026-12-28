// The state shared by the dashboard page, the pin button and the assistant: per scope, whether Undo is still available, and the last live write.

/** `noUndo`: scopes (cluster ids, "" for the global dashboard) whose last Undo said 409 nothing_to_undo, until the next write. */
const dashboard = $state<{ noUndo: string[] }>({ noUndo: [] });

/** The scope key of a page scope: "global" is "" on the wire. */
export const scopeKey = (scope: string) => (scope === 'global' ? '' : scope);

export const canUndo = (scope: string) => !dashboard.noUndo.includes(scope);

export function setCannotUndo(scope: string) {
  if (!dashboard.noUndo.includes(scope)) dashboard.noUndo = [...dashboard.noUndo, scope];
}

/** To call after each write of a scope: Undo is available again. */
export function wrote(scope: string): void {
  dashboard.noUndo = dashboard.noUndo.filter((s) => s !== scope);
}

/** The last write the assistant made to a dashboard, while it answers: `n` grows with each event so the page can react to each one. */
export const live = $state<{ value: { scope: string; block: string; n: number } | null }>({ value: null });

let lives = 0;

/** An assistant `dashboard` event: kept for the page, and Undo is told of the write. */
export function onLive(ev: { scope: string; block: string }): void {
  live.value = { scope: ev.scope, block: ev.block, n: ++lives };
  wrote(ev.scope);
}

/** The answer is over: a board opened later highlights nothing. */
export function endLive(): void {
  live.value = null;
}
