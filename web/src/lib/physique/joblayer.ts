import type { MoveBrokerLoad } from '../api/actions';
import type { Layer } from './layers';

// v34 P4b u10: the three layers of the map of a job (RE-6), as pure data of the type `Layer` of the map of the home. They read what the job still asks of each
// broker (`progress.brokers`): the part of the rest it receives, the part it sends as the leader, the places it holds. A broker the job does not name has no
// value. No date, no request, no rune: the spec plays it outside the browser.

export const JOB_LAYER_IDS = ['job-receive', 'job-send', 'job-slots'] as const;
export type JobLayerId = (typeof JOB_LAYER_IDS)[number];
/** The layer drawn when the address names none. */
export const JOB_LAYER_DEFAULT: JobLayerId = 'job-receive';

/** The layer an address names (`layer`) among these three; the default one for anything else. */
export const jobLayerIdOf = (v: string | null | undefined): JobLayerId => JOB_LAYER_IDS.find((l) => l === v) ?? JOB_LAYER_DEFAULT;

const mapOf = (id: JobLayerId, loads: MoveBrokerLoad[], value: (l: MoveBrokerLoad) => number): Layer => {
  const values = new Map<number, number | null>(loads.map((l) => [l.broker, Math.max(0, value(l))]));
  const max = Math.max(0, ...[...values.values()].map((v) => v ?? 0));
  const top = max > 0 ? ([...values].find(([, v]) => v === max)?.[0] ?? null) : null;
  const base = { id, label: `phys.layer.${id}`, unit: 'share' as const, approx: false, scale: 1 };
  // Nothing to say of a job that names no broker: the map says why instead of drawing empty marks.
  if (!loads.length) return { ...base, values, top: null, off: 'no_data', offReason: 'phys.layer.off.no_data' };
  return { ...base, values, top };
};

const part = (of: number, total: number) => (total > 0 ? of / total : 0);

/**
 * The three layers of a job. `receive` and `send`: the share of what is left to receive (or to send as the leader) in the whole job; `slots`: the moves
 * a broker holds (the larger of the two directions) over the number it may take at once (`per`).
 */
export function jobLayers(loads: MoveBrokerLoad[], per: number): Layer[] {
  const receive = loads.reduce((n, l) => n + l.receive_bytes, 0);
  const send = loads.reduce((n, l) => n + l.send_bytes, 0);
  return [
    mapOf('job-receive', loads, (l) => part(l.receive_bytes, receive)),
    mapOf('job-send', loads, (l) => part(l.send_bytes, send)),
    mapOf('job-slots', loads, (l) => part(Math.max(l.receiving, l.giving), per)),
  ];
}
