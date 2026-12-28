// What the server accepts of a photo (internal/compose/piece.go, internal/clusters/compose_pieces.go), set against what each function of
// photoObjects sends: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import * as photos from '../src/lib/photoObjects.ts';
import type { MessagePhotoBody } from '../src/lib/api/compose.ts';

const go = readFileSync(new URL('../../internal/compose/piece.go', import.meta.url), 'utf8');
const known = [...go.matchAll(/^\s*Kind\w+\s*=\s*"(\w+)"/gm)].map((m) => m[1]);

const say = (key: string) => key;
const verdict = { nom: 'n', texte: 't' };
const many = Array.from({ length: 30 }, (_, i) => ({ valeur: String(i), libelle: 'f' }));
const group = { at: 1, group: { name: 'g', state: 'Stable' }, summary: { lag: 3 }, positions: [{ topic: 't', partition: 0, lag: 3 }] };
const topic = { at: 1, summary: { name: 't', partitions: 1, replication: 3, min_isr: 2, under_replicated: 1, offline: 0 } };
const broker = { at: 1, id: 1, host: 'h', port: 9092, replicas: 1, leaders: 1, out_of_isr: 0 };

/** One call of each function, with everything it can carry. */
const SENT: Record<string, () => MessagePhotoBody> = {
  groupPhoto: () => photos.groupPhoto(group as never, 'c', say, String),
  topicPhoto: () => photos.topicPhoto(topic as never, 'c', say),
  brokerPhoto: () => photos.brokerPhoto(broker as never, 'c', say, String),
  connectPhoto: () => photos.connectPhoto({ connectors: 1, tasks: 1, tasks_running: 1 } as never, 'c', 1, say, String),
  schemaPhoto: () => photos.schemaPhoto('c', 1, 'Schemas', ['l']),
  curvePhoto: () => photos.curvePhoto({ title: 'x', lines: ['l'], image: 'aGk=' }, 'c', 'topic', 't', 1),
  screenPhoto: () => photos.screenPhoto('c', '/streams', 'Streams', 1, verdict, many),
};

test('every photo function has its sample here', () => {
  const made = Object.keys(photos).filter((n) => n.endsWith('Photo') && n !== 'samePhoto');
  assert.deepEqual(Object.keys(SENT).sort(), made.sort());
});

for (const [name, make] of Object.entries(SENT)) {
  test(`${name} sends a kind that the server accepts with what it carries`, () => {
    const p = make();
    assert.ok(known.includes(p.kind), p.kind);
    if (p.kind === 'view') assert.deepEqual([p.lines?.length ?? 0, p.bars, p.image], [0, undefined, undefined]);
    if (p.kind === 'screen') assert.deepEqual([p.bars, p.image], [undefined, undefined]);
    assert.ok((p.lines?.length ?? 0) <= 20);
  });
}
