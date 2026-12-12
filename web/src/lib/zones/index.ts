// The register of the zones: every `<domain>.zones.ts` of this folder exports `zones`, and they are gathered here.
import { t, type Key } from '../i18n';
import type { Zone } from './types';

const files = import.meta.glob<{ zones: Zone[] }>('./*.zones.ts', { eager: true });

/** Every zone of the register, in the order of the files then of each file. */
export const allZones: Zone[] = Object.keys(files)
  .sort()
  .flatMap((k) => files[k].zones);

/** « Domaine › Écran › Vue » of a zone, in the language of the interface. */
export function zoneLabel(z: Zone): string {
  return [t(`zones.domain.${z.to.domain}` as Key), z.to.screen, z.to.view].filter(Boolean).join(' › ');
}
