import { test } from 'node:test';
import assert from 'node:assert/strict';
import { screenPhoto } from '../src/lib/photoObjects.ts';

test('the photo of a screen says its verdict and its known figures', () => {
  const p = screenPhoto('c1', '/streams/app', 'app', 5, { nom: 'Stopped', texte: 'nothing is read' }, [{ valeur: '3', libelle: 'instances' }, { valeur: '—', libelle: 'kept', indisponible: true }]);
  assert.deepEqual(p.lines, ['Stopped · nothing is read', '3 instances']);
  assert.equal(p.object, 'app');
  assert.equal(p.link, '/c/c1/streams/app?at=5');
});
