// The names of a note linked or struck in the HTML of its Markdown: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { markdown, markNames } from '../src/lib/notes.ts';

const links = new Map([['orders.created', '/t/orders.created'], ['billing', '/g/billing']]);
const dead = new Set(['sms.outbox']);
const link = (name: string, href: string) => `<a class="name" href="${href}">${name}</a>`;

test('a whole word is linked, with the stop of its sentence left outside', () => {
  assert.equal(markNames(markdown('Read orders.created.'), links, dead), `<p>Read ${link('orders.created', '/t/orders.created')}.</p>`);
  assert.equal(markNames(markdown('`billing`, then billing'), links, dead), `<p><code>${link('billing', '/g/billing')}</code>, then ${link('billing', '/g/billing')}</p>`);
});

test('a longer name, a tag, an entity and the text of a link are left alone', () => {
  const html = markdown('orders.created.v1 <billing> [billing](https://example.org/billing)');
  assert.equal(markNames(html, links, dead), html.replace('&lt;billing', `&lt;${link('billing', '/g/billing')}`));
});

test('a deleted name is struck', () => {
  assert.equal(markNames(markdown('see sms.outbox'), links, dead), '<p>see <s class="name">sms.outbox</s></p>');
});
