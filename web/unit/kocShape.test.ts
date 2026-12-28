// Unit tests of what the board of the health of Koncierge computes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ownTip, grantLines, readInTime, cellGauge, cellText, causeOf, arrivals, chosen, todoOf, boxes, named, columns, tankRoom, wrap, lines, rowCauses, fullPhrase, merged, rows, shown, span, thickness, topline, type Say } from '../src/pages/health-koncierge/shape.ts';
import { fr } from '../src/lib/i18n/kocBoard.ts';
import type { HealthCell, HealthResources, KonciergeHealth } from '../src/lib/api/platform.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const say: Say = {
  t: (k, v) => fill(cat[k], v),
  tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { n, ...v }),
  size: (n) => `${n} o`,
  age: (ms) => `${ms} ms`,
  time: () => '13:11',
  date: () => '2 janvier',
  num: (n) => String(n),
};
const cell = (source: HealthCell['source'], o: Partial<HealthCell> = {}): HealthCell => ({ source, state: 'ok', level: 'ok', age_ms: 5000, every_ms: 30_000, warn_after_ms: 90_000, ...o });
const res = (o: Partial<HealthResources> = {}): HealthResources => ({
  at: 1000, heap_bytes: 10, sys_bytes: 20, goroutines: 7, volume_known: true, volume_total: 100, volume_free: 60, used_ratio: 0.4, meta_bytes: 1,
  per_day_bytes: 400, growth_7d_bytes: 0, projection: 'never', projection_days: -1, settles_bytes: 900, own_bytes: 5, scope: 'all', volume_level: 'ok', level: 'ok',
  clusters: [{ id: 'a', week_bytes: 1, marks_bytes: 0, per_day_bytes: 100 }, { id: 'b', week_bytes: 1, marks_bytes: 0, per_day_bytes: 300 }],
  ...o,
});
const health = (o: Partial<KonciergeHealth> = {}): KonciergeHealth => ({
  at: 1000, started_at: 0, verdict: { level: 'ok', code: 'ok', phrase: '' }, errors: [], resources: res(),
  clusters: ['a', 'b'].map((id) => ({ id, name: `k-${id}`, level: 'ok', cells: [cell('metadata'), cell('connect', { state: 'off', level: 'none', age_ms: -1 })] })),
  ...o,
});
const warnIn = (h: KonciergeHealth, i: number, o: Partial<HealthCell>) => {
  h.clusters[i].cells[0] = cell('metadata', o);
  return h;
};
const top = (h: KonciergeHealth, down = 0) => topline(h, down, say);

test('the clusters in default come first, then those that write the most; an unmeasured one has no size', () => {
  assert.deepEqual(rows(health()).map((r) => [r.c.id, r.perDay]), [['b', 300], ['a', 100]]);
  assert.deepEqual(rows(warnIn(health(), 0, { state: 'late', level: 'warn' })).map((r) => r.c.id), ['a', 'b']);
  assert.equal(rows(health({ resources: res({ clusters: [] }) }))[0].perDay, null);
  const many = rows(health({ clusters: Array.from({ length: 20 }, (_, i) => ({ id: `c${i}`, name: `c${i}`, level: 'ok', cells: [cell('metadata')] })) }));
  assert.equal(shown(many).named.length, 8);
  assert.equal(shown(many).rest.length, 12);
  assert.equal(shown(rows(health())).rest.length, 0);
});

test('the verdict is green only for what was read and found good', () => {
  assert.deepEqual([top(health()).verdict.niveau, top(health()).verdict.nom, top(health()).verdict.texte], ['ok', 'Koncierge voit tout', '2 sources lues à l’heure']);
  assert.equal(top(health({ clusters: [] })).verdict.niveau, 'mute');
  const pending = health();
  for (const c of pending.clusters) c.cells = [cell('metadata', { state: 'never', level: 'none', age_ms: -1 })];
  assert.equal(top(pending).verdict.niveau, 'mute');
  assert.equal(top(pending).items[0].libelle, '0 lus, 2 en attente');
  assert.deepEqual([top(health(), 1).verdict.niveau, top(health(), 1).verdict.texte], ['mute', 'Dernier état reçu à 13:11']);
});

test('the verdict follows that of the server: cluster not read, volume, late source', () => {
  const blind = warnIn(health({ verdict: { level: 'bad', code: 'main_never', phrase: '' } }), 0, { state: 'never', level: 'bad', failures: 3, age_ms: -1 });
  assert.equal(top(blind).verdict.nom, 'k-a n’est pas lu');
  assert.equal(top(blind).items[0].libelle, '1 lus, 1 non');
  const full = health({ verdict: { level: 'warn', code: 'resources', phrase: '' }, resources: res({ projection: 'days', projection_days: 9.4, volume_level: 'warn', reasons: ['projection_warn'] }) });
  assert.equal(top(full).verdict.nom, 'Volume plein dans 9 jours');
  const taken = health({ verdict: { level: 'warn', code: 'resources', phrase: '' }, resources: res({ used_ratio: 0.88, volume_level: 'warn', reasons: ['volume_warn'] }) });
  assert.equal(top(taken).verdict.nom, 'Volume occupé à 88 %');
  const late = warnIn(health({ verdict: { level: 'warn', code: 'source_late', phrase: '' } }), 1, { state: 'late', level: 'warn' });
  assert.deepEqual([top(late).verdict.nom, top(late).verdict.texte], ['1 source sur 2 hors limite', 'k-b, attendue toutes les 30 s']);
});

test('the figures: the share of the biggest writer, or what is yours; no measure is not 0', () => {
  assert.equal(top(health()).items[1].libelle, 'écrits par jour, 75 % par k-b');
  assert.equal(top(health({ resources: res({ scope: 'yours' }) })).items[1].libelle, 'écrits par jour par vos clusters');
  assert.equal(top(health({ resources: res({ at: 0, clusters: [] }) })).items[1].valeur, '—');
  assert.equal(top(health()).items[3].valeur, 'aucune erreur');
});

test('the causes and the gauge of a cell', () => {
  assert.equal(causeOf(cell('metadata', { state: 'partial', muted: [3] }), say), 'broker 3 muet');
  assert.equal(causeOf(cell('metadata', { state: 'failing', failures: 48 }), say), '48 échecs depuis le démarrage');
  assert.equal(causeOf(cell('metadata', { state: 'never', age_ms: -1 }), say), 'pas encore lue');
  assert.equal(causeOf(cell('metadata'), say), '');
  assert.deepEqual(cellGauge(cell('metadata', { age_ms: 45_000 })), { far: 0.5, pace: 1 / 3 });
  assert.deepEqual(cellGauge(cell('metadata', { age_ms: 900_000, paced_ms: 60_000, warn_after_ms: 180_000 })), { far: 1, pace: 1 / 3 });
  assert.equal(cellGauge(cell('metadata', { warn_after_ms: undefined })), null);
  assert.equal(cellGauge(cell('metadata', { age_ms: -1 })), null);
  assert.equal(span(3_700_000), '62 min');
});

test('never full is said of projection never alone; each other case has its own words', () => {
  const of = (o: Partial<HealthResources>) => fullPhrase(res(o), say);
  assert.equal(of({}).value, 'jamais plein');
  assert.equal(of({ projection: 'early' }).value, 'Trop tôt pour le dire');
  assert.equal(of({ projection: 'empty' }).value, 'Rien d’écrit encore');
  assert.equal(of({ projection: undefined }).value, 'pas encore mesuré');
  assert.equal(of({ volume_known: false, projection: undefined }).value, 'non mesurable ici');
  assert.equal(of({ at: 0 }).value, 'pas encore mesuré');
  assert.deepEqual([of({ projection: 'days', projection_days: 9.9 }).value, of({ projection: 'days', projection_days: 9.9 }).words], ['9 jours', 'avant d’être plein, à ce rythme']);
  assert.equal(of({ projection: 'days', projection_days: 0.4 }).value, 'moins d’un jour');
  assert.equal(of({ used_ratio: 0.88, volume_level: 'warn', reasons: ['volume_warn'] }).value, '88 %');
});

test('one line for one reason, the red first; the ribbons are as thick as what is written', () => {
  const e = (source: 'metadata' | 'offsets', sample: string, count: number) => ({ cluster: 'a', source, motif: source, sample, count, first_at: 0, last_at: count });
  const h = warnIn(health({ errors: [e('offsets', 'x', 9), e('metadata', 'y', 1), e('metadata', 'x', 2)] }), 0, { state: 'failing', level: 'bad' });
  assert.deepEqual(merged(h).map((m) => [m.sample, m.count, m.sources.length, m.bad]), [['x', 11, 2, true], ['y', 1, 1, true]]);
  assert.equal(thickness(100, 100, 20), 20);
  assert.equal(thickness(1, 1000, 20), 1.2);
});

test('a cell says its age, or why it has none; a source not tried yet is not a failure', () => {
  assert.deepEqual(cellText(cell('metadata'), say), { text: '5 s', quiet: false });
  assert.deepEqual(cellText(cell('metadata', { state: 'off', age_ms: -1 }), say), { text: '', quiet: true });
  assert.deepEqual(cellText(cell('metadata', { state: 'never', level: 'none', age_ms: -1 }), say), { text: 'en attente', quiet: true });
  assert.deepEqual(cellText(cell('metadata', { state: 'never', level: 'bad', age_ms: -1 }), say), { text: 'jamais', quiet: false });
  assert.equal(cellText(cell('metadata', { state: 'denied' }), say).text, 'refusée');
});

test('two causes at most under a line, one when the sources all say the same', () => {
  const h = health();
  h.clusters[0].cells = ['metadata', 'offsets', 'agents'].map((s, i) => cell(s as 'agents', { state: 'late', level: 'warn', every_ms: 30_000 * (i + 1) }));
  assert.equal(rowCauses(rows(h).find((r) => r.c.id === 'a')!, say).length, 2);
  h.clusters[0].lost = true;
  assert.equal(rowCauses(rows(h).find((r) => r.c.id === 'a')!, say).length, 1);
});

test('the drawing takes the width and the height of the card, and no less than it needs', () => {
  assert.equal(columns(1600).K1, 1586);
  assert.equal(columns(300).K1, 946);
  const l = lines(600, [true, false], false);
  assert.deepEqual(l.tops, [38, 117]);
  assert.equal(l.end, 171);
  assert.equal(lines(300, Array(20).fill(false), false).base, 32);
});

test('a cluster that writes no more says so under its line, before its late sources', () => {
  const stopped = health({ resources: res({ clusters: [{ id: 'a', week_bytes: 1, marks_bytes: 0, per_day_bytes: 100, disk_full: true }] }) });
  const a = rows(stopped).find((r) => r.c.id === 'a')!;
  assert.deepEqual(rowCauses(a, say), [{ source: null, level: 'bad', text: 'volume plein : rien n’est écrit' }]);
});

test('the block of Koncierge: the cylinder, the failures that fit, the ribbons in the liquid, the phrases wrapped', () => {
  assert.deepEqual(tankRoom(900, 0, false), { tank: 400, shown: 0 });
  assert.deepEqual(tankRoom(640, 6, false), { tank: 218, shown: 4 });
  assert.deepEqual(tankRoom(380, 6, false), { tank: 130, shown: 1 });
  assert.deepEqual(arrivals([10, 10], 100, 0, 200), [145, 155]);
  assert.deepEqual(arrivals([10], 198, 0, 200), [181]);
  assert.deepEqual(wrap('aa bb cc', 5, (s) => s.length), ['aa bb', 'cc']);
  assert.deepEqual(wrap('', 5, (s) => s.length), []);
});

test('the clusters gathered in boxes, and the field that names one', () => {
  assert.deepEqual(boxes(0, false), { cols: 4, height: 0 });
  assert.deepEqual(boxes(9, false), { cols: 4, height: 140 });
  assert.deepEqual(named(rows(health()), 'K-A').map((r) => r.c.id), ['a']);
  assert.equal(named(rows(health()), ' ').length, 2);
});

test('without an address the worst cluster is read, else the one that writes the most; nothing to do only when read', () => {
  assert.equal(chosen(rows(health()), null, null)?.row.c.id, 'b');
  assert.equal(chosen(rows(health()), 'a', 'metadata')?.cell?.source, 'metadata');
  assert.equal(chosen(rows(health()), 'a', null)?.cell, undefined);
  const late = warnIn(health(), 0, { state: 'late', level: 'warn' });
  assert.deepEqual([chosen(rows(late), null, null)?.row.c.id, chosen(rows(late), null, null)?.cell?.state], ['a', 'late']);
  assert.equal(todoOf(health(), 0, say), 'Rien à faire.');
  assert.equal(todoOf(late, 0, say), 'Rien dans l’immédiat : k-a répond, en retard.');
  assert.equal(todoOf(health({ clusters: [] }), 0, say), 'Ajouter un cluster.');
  const pending = health();
  for (const c of pending.clusters) c.cells = [cell('metadata', { state: 'never', level: 'none', age_ms: -1 })];
  assert.equal(todoOf(pending, 0, say), 'Attendre les premières lectures.');
  const full = health({ resources: res({ projection: 'days', projection_days: 9, reasons: ['projection_warn'] }) });
  assert.match(todoOf(full, 0, say), /^Agrandir le volume, ou garder moins longtemps l’historique de k-b : il en écrit 75 %/);
});

test('the errors add the counts of their groups; the memory has no level', () => {
  const e = (count: number) => ({ cluster: 'k-a', source: 'metadata' as const, sample: `x${count}`, count, first_at: 0, last_at: 0 });
  const items = top(health({ errors: [e(3), e(4)] })).items;
  assert.deepEqual([items[3].valeur, items[3].niveau], ['7 erreurs', 'warn']);
  assert.deepEqual([items.map((i) => i.id), items[2].niveau], [['clusters', 'day', 'memory', 'errors'], undefined]);
});

const kept = (o: object) => res({ clusters: [{ id: 'a', week_bytes: 1, marks_bytes: 0, per_day_bytes: 100, ...o }, { id: 'b', week_bytes: 1, marks_bytes: 0, per_day_bytes: 300 }] });
const badRes = { level: 'bad' as const, code: 'resources', phrase: '' };

test('a refused write comes before the share of the volume, and that before the day it is full', () => {
  const days = { projection: 'days' as const, projection_days: 20, used_ratio: 0.96, volume_level: 'bad' as const };
  const stopped = health({ verdict: badRes, resources: { ...kept({ store_error: 'io error' }), ...days, reasons: ['volume_bad', 'projection_warn', 'store_failing'] } });
  assert.equal(top(stopped).verdict.nom, 'Koncierge n’écrit plus');
  const taken = health({ verdict: badRes, resources: res({ ...days, reasons: ['volume_bad', 'projection_warn'] }) });
  assert.equal(top(taken).verdict.nom, 'Volume occupé à 96 %');
  assert.equal(todoOf(taken, 0, say), 'Agrandir le volume ou libérer de la place.');
  const full = fullPhrase({ ...kept({ disk_full: true }), ...days }, say);
  assert.deepEqual([full.value, full.level], ['rien n’est écrit', 'bad']);
});

test('to free room is said of a full disk only; any other refusal gives its reason', () => {
  const failing = health({ resources: kept({ store_error: 'database is locked' }) });
  assert.match(todoOf(failing, 0, say), /k-a.*database is locked/);
  assert.equal(rowCauses(rows(failing).find((r) => r.c.id === 'a')!, say)[0].text, 'écriture refusée : database is locked');
  assert.equal(todoOf(health({ resources: kept({ disk_full: true, store_error: 'x' }) }), 0, say), 'Libérer de la place : l’historique de k-a est refusé.');
});

test('the advice follows the verdict: the volume before a cluster not read, when it is the verdict', () => {
  const h = warnIn(health({ verdict: badRes, resources: res({ used_ratio: 0.97, volume_level: 'bad', reasons: ['volume_bad'] }) }), 0, { state: 'never', level: 'bad', age_ms: -1 });
  assert.equal(todoOf(h, 0, say), 'Agrandir le volume ou libérer de la place.');
  h.verdict = { level: 'bad', code: 'main_never', phrase: '' };
  assert.match(todoOf(h, 0, say), /^Tester la connexion à k-a/);
});

test('an annex source is named with its own age; nothing for now only while late in orange', () => {
  const of = (source: HealthCell['source'], o: Partial<HealthCell>) => {
    const h = health();
    h.clusters[0].cells = [cell('metadata'), cell(source, { level: 'warn', ...o })];
    return todoOf(h, 0, say);
  };
  assert.equal(of('connect', { state: 'failing', age_ms: 600_000 }), 'Tester Connect de k-a : dernière lecture il y a 10 min.');
  assert.equal(of('registry', { state: 'never', age_ms: -1 }), 'Tester le registre de schémas de k-a : aucune lecture n’est passée.');
  assert.equal(of('agents', { state: 'late' }), 'Rien dans l’immédiat : lecture en retard pour les agents de k-a.');
  assert.equal(of('connect', { state: 'late', level: 'bad', age_ms: 600_000 }), 'Tester Connect de k-a : dernière lecture il y a 10 min.');
  assert.equal(todoOf(warnIn(health(), 0, { state: 'late', level: 'bad', age_ms: 600_000 }), 0, say), 'Tester la connexion à k-a : ses chiffres datent de 10 min.');
});

test('agents that refuse the password are told as such, not as a Kafka right', () => {
  const right = { operation: 'Authenticate', resource: 'Agent' };
  const h = health();
  h.clusters[0].cells = [cell('metadata'), cell('agents', { state: 'denied', level: 'warn', right, rights: [right] })];
  assert.equal(todoOf(h, 0, say), 'Vérifier les identifiants des agents de k-a.');
  assert.equal(causeOf(h.clusters[0].cells[1], say), 'identifiants refusés');
});

test('a source tried and never read is not awaited; a lost cluster is another one or not started', () => {
  assert.deepEqual(cellText(cell('connect', { state: 'never', level: 'warn', age_ms: -1 }), say), { text: 'jamais', quiet: false });
  const h = health();
  h.clusters[0].cells = [cell('metadata', { state: 'never', level: 'bad', age_ms: -1, failures: 3 }), cell('connect', { state: 'never', level: 'warn', age_ms: -1, failures: 1 })];
  assert.equal(rowCauses(rows(h).find((r) => r.c.id === 'a')!, say).length, 2);
  assert.equal(causeOf(cell('metadata', { state: 'lost' }), say), 'autre cluster à cette adresse, ou pas démarré');
  assert.equal(todoOf(warnIn(health(), 0, { state: 'lost', level: 'bad' }), 0, say), 'Vérifier l’adresse de k-a : autre cluster à cette adresse, ou pas démarré.');
});

test('seen in part, the advice names no cluster nor share, and the sizes are those of your clusters', () => {
  const resources = res({ scope: 'yours', projection: 'days', projection_days: 9, reasons: ['projection_warn'] });
  assert.equal(todoOf(health({ resources }), 0, say), 'Agrandir le volume, ou garder moins longtemps l’historique de vos clusters.');
  assert.equal(fullPhrase(res({ scope: 'yours' }), say).sub, 'à ce rythme : 900 o d’historique au plus pour vos clusters, l’ancien s’efface');
});

test('read on time is said only when every main source of every cluster was read so', () => {
  assert.equal(readInTime(rows(health())), true);
  assert.equal(readInTime(rows(warnIn(health(), 0, { state: 'never', level: 'none', age_ms: -1 }))), false);
  assert.equal(readInTime(rows(warnIn(health(), 0, { state: 'sim', level: 'none', age_ms: -1 }))), false);
});

test('the lines of a right on a named resource are found', () => {
  const rights = [{ operation: 'Read', resource: 'Topic', name: '__consumer_offsets', copy: ['a'] }, { operation: 'Describe', resource: 'Cluster', name: 'kafka-cluster', copy: ['b'] }];
  assert.deepEqual(grantLines(rights, ['Read Topic __consumer_offsets']), ['a']);
  assert.deepEqual(grantLines(rights, ['Describe Cluster']), ['b']);
});

test('seen in part, the base of Koncierge is neither shown at 0 nor added: it is said to be left out', () => {
  assert.equal(ownTip(res({ scope: 'yours', meta_bytes: undefined }), say), 'Ce que Koncierge garde pour vos clusters : 5 o, sans sa propre base.');
  assert.equal(ownTip(res(), say), 'Ce que Koncierge garde : 5 o. Sa base : 1 o.');
});

test('a day worked out on less than a day of history is said as the latest it can be', () => {
  const resources = res({ projection: 'days', projection_days: 9.4, projection_at_most: true, reasons: ['projection_warn'] });
  const full = fullPhrase(resources, say);
  assert.deepEqual([full.value, full.sub], ['au plus 10 jours', 'au plus tard le 2 janvier']);
  assert.equal(top(health({ verdict: { level: 'warn', code: 'resources', phrase: '' }, resources })).verdict.nom, 'Volume plein dans au plus 10 jours');
});
