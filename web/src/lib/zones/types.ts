// The register of the zones of the screens (v34): every block that the v33 shows, with the place it takes in the v34 structure
// (domain › screen or panel › view switched inside the page) and what becomes of it. It drives the overlay `?zones=1` (v33.1)
// and the arbitration, domain by domain. Rule decided on 02/12: a zone of the v33 stays as it is unless a decision says otherwise.

/** The five domains of the v34 bar, plus the frame shown on every screen and what lives outside the domains. */
export type Domain = 'socle' | 'hors' | 'physique' | 'donnees' | 'consommation' | 'exploitation' | 'organisation';

/**
 * What becomes of the zone in the v34.
 * - garde: same content and same form, at the same place in the new frame;
 * - deplacee: same content and same form, on another screen, panel or view;
 * - evolue: a change of form is proposed (a drawing instead of a table, another axis…); the content stays whole;
 * - fusion: its figures are proposed to go into another zone, named by `into`;
 * - nouvelle: a view that the v34 mock-up brings, added, it replaces nothing.
 */
export type ZoneState = 'garde' | 'deplacee' | 'evolue' | 'fusion' | 'nouvelle';

/** Where the arbitration stands: every move or change is proposed until the user says. */
export type ZoneDecision = 'proposee' | 'validee' | 'refusee';

export type Zone = {
  /** Number of the register of the blocks, e.g. `SO-11`, `PH-3`; `NV-…` for a new one. */
  id: string;
  /** French name of the zone, as the user would say it. */
  name: string;
  /** Components that draw it today (empty for a new one). */
  components: string[];
  /** CSS selectors that find it on a page of the v33 (existing `data-testid` first); empty for a new one. */
  sel: string[];
  /** What it shows, in a few words. */
  shows: string;
  /** Switches it has today (kind of view, axis, period, unit…), in a few words; empty when none. */
  switches: string;
  /** Where it goes in the v34: domain › screen or panel › view switched inside the page (optional). */
  to: { domain: Domain; screen: string; view?: string };
  state: ZoneState;
  /** For `fusion`: the id of the zone that takes its figures. */
  into?: string;
  /** For `evolue`, `fusion` and `nouvelle`: the change proposed, in a sentence; and the screen of the mock-up when there is one. */
  proposal?: string;
  mock?: string;
  decision: ZoneDecision;
};
