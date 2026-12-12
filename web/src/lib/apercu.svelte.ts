// The reminder of the preview of an action in the right column (lot G): what a gesture panel says of itself while a preview is shown, and who
// said it. One at a time; the column draws it (`PlanReminder`), the panel keeps everything that decides. Not a Snippet: a panel that is not in
// the frame's tree could not give one to the `Screen` that holds the column, so it gives what the reminder says and `Screen` draws it.

/** What the reminder says: the gesture, the cluster, and what « See the preview » does. */
export interface Rappel {
  titre: string;
  cluster: string;
  voir: () => void;
}

export const apercu = $state<{ owner: object | null; rappel: Rappel | null }>({ owner: null, rappel: null });

/** A panel sets its reminder, taking the place of any other. */
export function poserRappel(owner: object, rappel: Rappel) {
  apercu.owner = owner;
  apercu.rappel = rappel;
}

/** The panel takes its reminder away; one that is not its own stays. */
export function oterRappel(owner: object) {
  if (apercu.owner !== owner) return;
  apercu.owner = null;
  apercu.rappel = null;
}
