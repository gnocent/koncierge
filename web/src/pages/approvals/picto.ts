// The picture of a kind of request, or of its genre (`topic`, `acl`...): what it does, at a glance.
import type { Picto } from '../../lib/pictos';

const KINDS: Record<string, Picto> = { 'topic.delete': 'broom', 'topic.purge': 'broom', 'topic.config': 'configuration', 'topic.replay': 'replay' };
const GENRES: Record<string, Picto> = { topic: 'queue', offsets: 'people', group: 'people', acl: 'lock', quota: 'lock', scram: 'lock', placement: 'crown', connector: 'plug', task: 'plug', message: 'messages', schema: 'schema' };

export const kindPicto = (kind: string): Picto => KINDS[kind] ?? GENRES[kind.split('.')[0]] ?? 'stamp';
