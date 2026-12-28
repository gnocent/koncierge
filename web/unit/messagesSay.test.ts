// The sentence of the Messages screen stays on one line: what gives way, and in which order. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
// The modules of the application import without an extension, and read the preferences of the browser.
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte')) return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { fit } = await import('../src/pages/messages/say.ts');
type Piece = import('../src/pages/messages/say.ts').Piece;

// Widths near those of the page: 7,8 px a letter of a title, 6,6 px of a small line.
const measure = (s: string, strong: boolean) => s.length * (strong ? 7.8 : 6.6);
const NAME = 'commerce.europe-west.checkout.orders.created.enriched-with-customer-profile.v12';
assert.ok(NAME.length >= 78);
const fr = (topic: string): Piece[] => [
  { id: 'what', lead: 'Lire', icon: 'stopwatch', title: 'les 100 derniers messages', short: 'les 100 derniers', sub: '≈ 2 min de production' },
  { id: 'topic', lead: 'de', icon: 'messages', title: topic, sub: '840 msg/s', cut: 'name' },
  { id: 'partitions', lead: 'sur', icon: 'checklist', title: 'toutes les partitions', short: 'toutes partitions', sub: '24, sur 3 brokers' },
  { id: 'where', lead: '', icon: 'filter', title: 'sans condition', sub: '12 champs connus', cut: 'condition' },
];
const en: Piece[] = [
  { id: 'what', lead: 'Read', icon: 'stopwatch', title: 'the last 100 messages', short: 'the last 100', sub: '≈ 2 min of production' },
  { id: 'topic', lead: 'of', icon: 'messages', title: 'orders.created.v1', sub: '840 msg/s', cut: 'name' },
  { id: 'partitions', lead: 'on', icon: 'checklist', title: 'all partitions', sub: '24, on 3 brokers' },
  { id: 'where', lead: '', icon: 'filter', title: 'no condition', sub: '12 known fields', cut: 'condition' },
];
const REST = 160;
const title = (s: ReturnType<typeof fit>, id: string) => s.pieces.find((p) => p.id === id)!.shown;

test('with room, nothing is shortened', () => {
  const s = fit(fr('orders.created.v1'), 1500, REST, measure);
  assert.deepEqual([s.short, s.bare, s.fits], [false, false, true]);
  assert.equal(title(s, 'what'), 'les 100 derniers messages');
  assert.equal(title(s, 'topic'), 'orders.created.v1');
});

test('a long name is cut in its middle, both ends kept', () => {
  for (const width of [900, 1131, 1500]) {
    const s = fit(fr(NAME), width, REST, measure);
    assert.ok(s.width <= width, `${width}: ${s.width}`);
    const cut = title(s, 'topic');
    assert.match(cut, /^commerc.*….*v12$/);
    assert.equal(s.pieces.find((p) => p.id === 'topic')!.title, NAME);
  }
});

test('the wording shortens before the pictograms leave, and they leave before the name is cut more', () => {
  const [wide, middle, narrow] = [1500, 1131, 900].map((w) => fit(fr(NAME), w, REST, measure));
  assert.equal(wide.bare, false);
  assert.equal(title(wide, 'what'), 'les 100 derniers messages');
  assert.equal(middle.short, true);
  assert.equal(title(middle, 'partitions'), 'toutes partitions');
  assert.equal(narrow.bare, true);
  assert.ok(title(narrow, 'topic').length < title(middle, 'topic').length);
});

test('in English too, and it says when nothing is enough', () => {
  for (const width of [900, 1131, 1500]) assert.ok(fit(en, width, REST, measure).fits, `${width}`);
  assert.equal(fit(en, 300, REST, measure).fits, false);
});

test('the small line has its shorter wording with the titles, never before', () => {
  const pieces: Piece[] = [{ id: 'readers', lead: 'lus par', icon: 'people', title: '2 consumer groups', sub: 'positions lues avec les messages', shortSub: 'positions à la lecture' }];
  assert.equal(fit(pieces, 1500, REST, measure).pieces[0].sub, 'positions lues avec les messages');
  assert.equal(fit(pieces, 100, REST, measure).pieces[0].sub, 'positions à la lecture');
});
