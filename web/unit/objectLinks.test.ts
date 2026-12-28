// Every address of a screen written in the interface must lead to a screen, on a tab that screen knows: a dead link reads as a lost object.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { match } from '../src/lib/routes.ts';
import { objectPath } from '../src/lib/objectPath.ts';

const src = join(import.meta.dirname, '../src');

// The values of `tab`, `view`, `pane` and `block` that the screen of a route reads; a route or a key left out takes none.
const KNOWN: Record<string, Record<string, string[]>> = {
  topic: { tab: ['summary', 'description', 'messages', 'partitions', 'consumers', 'config', 'activity', 'placement'], view: ['balance', 'curves', 'history', 'access', 'masking', 'batches', 'schemas'] },
  broker: { tab: ['description', 'summary', 'replicas', 'health', 'restarts', 'config', 'activity'], view: ['curves', 'repl', 'all'] },
  group: { view: ['flow', 'description', 'topics', 'members', 'access', 'activity'] },
  org: { tab: ['topics', 'groups', 'teams', 'notes'] },
  flow: { view: ['physical', 'path'] },
  alerts: { view: ['history', 'rules', 'channels'] },
  security: { tab: ['acls', 'users', 'quotas', 'principal'] },
  connector: { view: ['history', 'summary', 'flow', 'config'] },
  stream: { view: ['activity', 'summary', 'members'] },
  schemas: { view: ['text', 'history', 'readers', 'fields', 'diff'] },
  operations: { block: ['history', 'declared'] },
  moves: { view: ['draw', 'time', 'table'] },
  machine: { pane: ['activity', 'health'] },
  rack: { pane: ['activity'] },
};

// A screen named by a variable cannot be read from the text: each one is listed, so that a new one is looked at.
const OPAQUE: string[] = ['pages/Operations.svelte ${link}', 'pages/compare/Compare.svelte ${a.to}'];

const ADDRESS = /`((?:\$\{(?:base|c)\}|\/c\/\$\{(?:[^{}]|\{[^{}]*\})*\})\/(?:\$\{(?:[^{}]|\{[^{}]*\})*\}|[^`$\s])*)`(\s*,\s*\{[^{}]*\})?/g;
const HOLE = /\$\{((?:[^{}]|\{[^{}]*\})*)\}/;

/** The addresses a template stands for: a choice between two words gives both, any other hole a number (it fits every name). */
function fill(template: string): string[] {
  const m = HOLE.exec(template);
  if (!m) return [template];
  const words = [...m[1].matchAll(/[?:]\s*'([^']*)'/g)].map((w) => w[1]);
  return (words.length > 1 ? words : ['1']).flatMap((w) => fill(template.slice(0, m.index) + w + template.slice(m.index + m[0].length)));
}

function wrong(address: string, extra: string): string | undefined {
  const url = new URL(address, 'http://x');
  for (const [, key, value] of extra.matchAll(/\b(tab|view|pane|block):\s*'([^']*)'/g)) url.searchParams.set(key, value);
  const route = match(url.pathname).name;
  if (route === 'notfound') return 'no screen';
  for (const key of ['tab', 'view', 'pane', 'block']) {
    const value = url.searchParams.get(key);
    if (value && value !== '1' && !KNOWN[route]?.[key]?.includes(value)) return `${route} has no ${key}=${value}`;
  }
}

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? files(join(dir, e.name)) : /\.(ts|svelte)$/.test(e.name) ? [join(dir, e.name)] : []));
}

test('every address written in the interface leads to a screen and to a tab it knows', () => {
  const bad: string[] = [];
  const opaque = new Set<string>();
  for (const file of files(src)) {
    const name = relative(src, file);
    if (name.startsWith('lib/api') || name === 'lib/plan.svelte.ts') continue; // the addresses of the API, and the keys of what was asked of it
    for (const [, template, extra = ''] of readFileSync(file, 'utf8').matchAll(ADDRESS)) {
      const rest = template.replace(/^(\$\{(base|c)\}|\/c\/\$\{(?:[^{}]|\{[^{}]*\})*\})/, '');
      const first = /^\/(\$\{(?:[^{}]|\{[^{}]*\})*\})/.exec(rest)?.[1];
      if (first && !/'[^']*'\s*:\s*'/.test(first)) {
        opaque.add(`${name} ${first}`);
        continue;
      }
      for (const address of fill(`/c/1${rest}`)) {
        const why = wrong(address, extra);
        if (why) bad.push(`${name}: ${template} (${why})`);
      }
    }
  }
  assert.deepEqual(bad, []);
  assert.deepEqual([...opaque].sort(), OPAQUE);
});

test('the address of an object of each kind is that of a screen', () => {
  for (const kind of ['topic', 'group', 'broker', 'host', 'machine', 'rack', 'connector', 'application', 'stream', 'schema', 'subject']) {
    const path = objectPath('/c/1', kind, kind === 'broker' ? '1' : 'a b/c');
    assert.ok(path, kind);
    assert.equal(wrong(path, ''), undefined, `${kind}: ${path}`);
  }
  assert.equal(objectPath('/c/1', 'cluster', 'x'), undefined);
});
