// The band of the map, kept while a rack or a machine is shown: coming back draws it at once.
import type { BandKey, BandSerie } from '../../lib/physique/bandSeries';
import type { OverviewData } from '../../lib/overviewSummary';

export class Kept {
  overview = $state.raw<OverviewData | null>(null);
  overviewOf = '';
  curves = $state.raw<Partial<Record<BandKey, BandSerie>>>({});
  curvesOf = '';
}
