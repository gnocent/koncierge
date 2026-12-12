import type { HealthSource } from './api';

/** The six sources of a cluster, in the order of the rows of the grid. */
export const SOURCES: HealthSource[] = ['metadata', 'offsets', 'metalog', 'agents', 'connect', 'registry'];
