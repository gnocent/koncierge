// The drawing of the ACLs by team: the size of the boxes and of the ribbons, their colours, and the advice picked: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { TeamFrom, TeamLink, TeamTo } from '../src/lib/api/security.ts';
import { chosenTeam, layoutTeams, nearTeams, ribbonWidth, RIBBON_MAX, BOX_MIN, teamAdvice, teamAddress, teamsMinHeight, teamsUsable } from '../src/pages/security/acl/teams.ts';

const team = (name: string, accounts: number): TeamFrom => ({ kind: 'team', name, accounts });
const land = (name: string, topics: number): TeamTo => ({ kind: 'team', name, topics });
const link = (from: number, to: number, right: 'write' | 'read', topics: number, accounts = 1, who = ['User:a']): TeamLink => ({ from, to, right, topics, accounts, who: who.map((principal) => ({ principal, pattern: 'literal', name: 'x', topics })) });

const from: TeamFrom[] = [team('sales', 4), team('payments', 1), { kind: 'none', name: '', accounts: 18 }, { kind: 'everyone', name: '', accounts: 0 }];
const to: TeamTo[] = [land('sales', 3), land('payments', 2), { kind: 'none', name: '', topics: 2 }];
const links = [link(0, 0, 'write', 3), link(1, 0, 'read', 2), link(2, 1, 'write', 1, 2, ['User:feed-2', 'User:feed-3']), link(3, 0, 'read', 1, 1, ['User:*'])];

test('a ribbon is the wider the more topics, and never wider than the bound', () => {
  assert.ok(ribbonWidth(1) < ribbonWidth(4) && ribbonWidth(4) < ribbonWidth(25));
  assert.equal(ribbonWidth(5000), RIBBON_MAX);
  assert.ok(ribbonWidth(0) > 0);
});

test('a box is 44 high at least, even with many teams, and the card is then taller than the drawing', () => {
  const many = Array.from({ length: 30 }, (_, i) => team(`t${i}`, 1));
  const d = layoutTeams({ from: many, to: many.map((f) => land(f.name, 1)), links: [] }, 1200, 500);
  assert.ok(d.from.every((b) => b.h >= BOX_MIN));
  assert.ok(teamsMinHeight({ from: many, to: [] }) >= 30 * BOX_MIN);
  const last = d.from.at(-1)!;
  assert.ok(last.y + last.h <= teamsMinHeight({ from: many, to: [] }));
});

test('the ribbons of a box are stacked inside it, whatever their topics', () => {
  const big = [link(0, 0, 'write', 5000), link(0, 1, 'read', 5000), link(0, 2, 'read', 5000), link(1, 0, 'write', 5000)];
  const d = layoutTeams({ from, to, links: big }, 1200, 560);
  const box = d.from[0];
  const mine = d.links.filter((l) => l.link.from === 0);
  const top = Math.min(...mine.map((l) => l.a[1] - l.w / 2));
  const bottom = Math.max(...mine.map((l) => l.a[1] + l.w / 2));
  assert.ok(top >= box.y && bottom <= box.y + box.h);
  assert.ok(d.links.every((l) => l.w > 0 && l.w <= RIBBON_MAX));
});

test('grey at home, blue writes, violet reads, amber without a team or for any account', () => {
  const d = layoutTeams({ from, to, links: [...links, link(0, 0, 'read', 3), link(0, 1, 'write', 2)] }, 1200, 560);
  const colour = (f: number, t: number, right: string) => d.links.find((l) => l.link.from === f && l.link.to === t && l.link.right === right)?.tint;
  assert.equal(colour(0, 0, 'read'), 'plain');
  assert.equal(colour(0, 1, 'write'), 'produced');
  assert.equal(colour(1, 0, 'read'), 'read');
  assert.equal(colour(2, 1, 'write'), 'warn');
  assert.equal(colour(3, 0, 'read'), 'warn');
  // What stays at home is drawn first.
  assert.equal(d.links[0].home, true);
  assert.equal(d.links.findIndex((l) => !l.home) > d.links.findLastIndex((l) => l.home), true);
});

test('a team of the same name on the other side is not home when the box is without a team', () => {
  const d = layoutTeams({ from: [{ kind: 'none', name: '', accounts: 2 }], to: [{ kind: 'none', name: '', topics: 1 }], links: [link(0, 0, 'read', 1)] }, 1200, 400);
  assert.equal(d.links[0].tint, 'warn');
  assert.equal(d.links[0].home, false);
});

test('a team that no ribbon touches is drawn pale, and a ribbon to a missing box is dropped', () => {
  const d = layoutTeams({ from, to, links: [link(0, 0, 'write', 3), link(9, 0, 'read', 1)] }, 1200, 560);
  assert.equal(d.links.length, 1);
  assert.deepEqual(d.from.map((b) => b.linked), [true, false, false, false]);
});

test('beside the team chosen, only the boxes that one of its ribbons reaches stay in full, each on its own side', () => {
  // payments comes in at the left of sales: its own topics, at the right, are none of sales'.
  const near = nearTeams({ from, to, links }, 'sales');
  assert.deepEqual([...near.from].sort(), ['*', 'payments', 'sales']);
  assert.deepEqual([...near.to], ['sales']);
  assert.deepEqual([...nearTeams({ from, to, links }, '-').to].sort(), ['-', 'payments']);
  assert.deepEqual([...nearTeams({}, 'sales').from], ['sales']);
});

test('the addresses of a box: the team, a dash without a team, a star for any account', () => {
  assert.equal(teamAddress(from[0]), 'team:sales');
  assert.equal(teamAddress(from[2]), 'team:-');
  assert.equal(teamAddress(from[3]), 'team:*');
  assert.equal(chosenTeam({ from, to, links }, 'team:payments'), 'payments');
  assert.equal(chosenTeam({ from, to, links }, null), 'sales');
  // The first with accounts that a ribbon touches; none is chosen that would fade every ribbon, and an address that names no box is ignored.
  assert.equal(chosenTeam({ from: [team('a', 0), team('b', 2), team('c', 1)], to: [land('a', 1)], links: [link(0, 0, 'write', 1), link(2, 0, 'read', 1)] }, null), 'c');
  assert.equal(chosenTeam({ from: [team('a', 0), { kind: 'none', name: '', accounts: 9 }], to: [land('a', 1)], links: [link(1, 0, 'read', 1)] }, null), '');
  assert.equal(chosenTeam({ from, to, links }, 'team:gone'), 'sales');
  assert.equal(chosenTeam({ from, to, links }, 'team:*'), '*');
  assert.equal(chosenTeam({}, null), '');
});

test('the advice: declare the teams, else the account without a team that writes, else any account that writes, else nothing', () => {
  // Adapted: "declare" is said by the server's count of named accounts (`teamed` 0), no longer read from the boxes.
  assert.deepEqual(teamAdvice({ from: [team('sales', 0), { kind: 'none', name: '', accounts: 9 }], to, links: [link(1, 0, 'write', 1)], named: 9, teamed: 0 }), { kind: 'declare', named: 9 });
  assert.deepEqual(teamAdvice({ from, to, links }), { kind: 'no_team', principal: 'User:feed-2', team: 'payments' });
  assert.deepEqual(teamAdvice({ from, to, links: [link(3, 0, 'write', 1, 1, ['User:*']), link(0, 0, 'read', 1)] }), { kind: 'everyone', team: 'sales' });
  assert.deepEqual(teamAdvice({ from, to, links: [link(2, 0, 'read', 1), link(0, 1, 'write', 1)] }), { kind: 'none' });
  // An account without a team that writes at topics without a team is nobody's business.
  assert.deepEqual(teamAdvice({ from, to, links: [link(2, 2, 'write', 1)] }), { kind: 'none' });
});

test('declare is said from the count of the accounts named, never from the boxes: not under a filter, not without an ACL', () => {
  const hint = { prefix: 'orders-', accounts: 4, team: 'sales' };
  assert.deepEqual(teamAdvice({ from, to, links, named: 41, teamed: 0, hint }), { kind: 'declare', named: 41, hint });
  // Boxes without accounts, but an account has a team (the filter kept the others): no.
  assert.equal(teamAdvice({ from: [team('sales', 0), { kind: 'none', name: '', accounts: 3 }], to, links: [link(1, 0, 'write', 1)], named: 5, teamed: 2 }).kind, 'no_team');
  // No ACL, or all the accounts are super users left out: nothing is named, nothing to declare.
  assert.equal(teamAdvice({ from: [team('sales', 0)], to, links: [], named: 0, teamed: 0 }).kind, 'none');
});

test('without any team among the accounts, the left column has the boxes without a team only, and the ribbons keep their positions', () => {
  const bare = { from, to, links: [link(2, 1, 'write', 1), link(3, 0, 'read', 1)], named: 22, teamed: 0 };
  const d = layoutTeams(bare, 1200, 560);
  assert.deepEqual(d.from.map((b) => b.side.kind), ['none', 'everyone']);
  assert.deepEqual(d.from.map((b) => b.i), [2, 3]);
  assert.ok(d.from.every((b) => b.linked));
  assert.equal(d.links.length, 2);
  // Otherwise every team is drawn.
  assert.equal(layoutTeams({ ...bare, teamed: 3 }, 1200, 560).from.length, 4);
});

test('a reading that is late keeps its figures', () => {
  assert.equal(teamsUsable({ state: 'pending', from }), true);
  assert.equal(teamsUsable({ state: 'pending' }), false);
  assert.equal(teamsUsable({ state: 'ok', from: [] }), true);
  assert.equal(teamsUsable({ state: 'error' }), false);
  assert.equal(teamsUsable(null), false);
});
