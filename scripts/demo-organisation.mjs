// Teams, critical marks and notes for a demo or a test server, through the product's own API only.
// Usage: KONCIERGE_PASSWORD=… node scripts/demo-organisation.mjs http://127.0.0.1:8215 [--foule]
// The account (KONCIERGE_USER, `ops` by default) must be a super administrator. It replaces the teams of the server.
const [base, ...flags] = process.argv.slice(2);
const crowd = flags.includes('--foule');
if (!base || !process.env.KONCIERGE_PASSWORD) {
  console.error('usage: KONCIERGE_PASSWORD=… node scripts/demo-organisation.mjs <address> [--foule]');
  process.exit(2);
}

let cookie = '';
let csrf = '';
async function call(method, path, body) {
  const headers = { cookie, 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf };
  if (body) headers['Content-Type'] = 'application/json';
  const r = await fetch(`${base}/api/v1${path}`, { method, headers, body: body && JSON.stringify(body) });
  const text = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text.slice(0, 300)}`);
  const set = r.headers.getSetCookie().map((c) => c.split(';')[0]);
  if (set.length) cookie = set.join('; ');
  return text ? JSON.parse(text) : undefined;
}

await call('POST', '/login', { name: process.env.KONCIERGE_USER ?? 'ops', password: process.env.KONCIERGE_PASSWORD });
csrf = (await call('GET', '/session')).csrf ?? '';

const clusters = (await call('GET', '/clusters')).items.map((c) => c.id);
const topics = new Map();
const groups = new Map();
for (const id of clusters) {
  for (const t of (await call('GET', `/clusters/${id}/teams/objects?type=topic&limit=10000`)).items) topics.set(t.name, id);
  for (const g of (await call('GET', `/clusters/${id}/teams/objects?type=group&limit=10000`)).items) groups.set(g.name, id);
}

// The teams: one rule per prefix of the names, dealt in turn; one prefix in six is left to nobody.
const NAMES = ['Commandes', 'Paiement', 'Logistique', 'Catalogue', 'Données'];
const many = crowd ? 60 : NAMES.length;
const escape = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const prefix = (n) => /^[^.-]+[.-]/.exec(n)?.[0];
let units = [...new Set([...topics.keys(), ...groups.keys()].map((n) => (prefix(n) ? `^${escape(prefix(n))}` : `^${escape(n)}$`)))];
if (units.length < many * 1.2) units = [...topics.keys(), ...groups.keys()].map((n) => `^${escape(n)}$`);
units = [...new Set(units)].sort();
const teams = Array.from({ length: many }, (_, i) => ({ name: NAMES[i % 5] + (i < 5 ? '' : ` ${Math.floor(i / 5) + 1}`), topics: [], groups: [] }));
units.filter((_, i) => i % 6 !== 5).forEach((rule, i) => {
  teams[i % many].topics.push(rule);
  teams[i % many].groups.push(rule);
});
const section = await call('GET', '/settings/sections/teams');
const saved = await call('PUT', '/settings/sections/teams', { base_version: section.base_version, comment: 'demo teams', value: teams });

// Marks and notes, on the first cluster.
const first = clusters[0];
const here = (m) => [...m].filter(([, id]) => id === first).map(([n]) => n);
const [mine, theirs] = [here(topics), here(groups)];
for (const n of mine.slice(0, 3)) await call('PUT', `/clusters/${first}/topics/${encodeURIComponent(n)}/critical`, { critical: true });
for (const n of theirs.slice(0, 2)) await call('PUT', `/clusters/${first}/groups/${encodeURIComponent(n)}/critical`, { critical: true });
const note = (title, keywords, team) => call('POST', '/notes', { title, keywords, ...(team ? { team } : { cluster: first }), body: `## À quoi il sert\n\nVoir ${title}.\n\n## Que faire\n\nPrévenir l'équipe.\n` });
const known = (await call('GET', '/notes')).items?.length;
if (!known) {
  const subjects = [...mine, ...theirs];
  const count = Math.min(crowd ? 300 : 8, subjects.length);
  for (let i = 0; i < count; i++) await note(`Reprendre ${subjects[i]}`, ['exploitation', i % 2 ? 'astreinte' : 'reprise'], i % 4 === 3 ? teams[i % many].name : undefined);
  // A note that names a topic deleted since.
  const gone = `demo.ancien-${Date.now()}`;
  const act = async (body) => {
    const plan = await call('POST', `/clusters/${first}/actions/plan`, body);
    await call('POST', `/clusters/${first}/actions/execute`, { ...body, fingerprint: plan.fingerprint, confirm: body.topic });
  };
  const listed = async () => (await call('GET', `/clusters/${first}/teams/objects?type=topic&q=${gone}`)).items.length > 0;
  await act({ kind: 'topic.create', topic: gone, partitions: 3, replication: 3 });
  for (let i = 0; i < 60 && !(await listed()); i++) await new Promise((ok) => setTimeout(ok, 2000));
  await note(`Archive ${gone}`, ['archive']);
  await act({ kind: 'topic.delete', topic: gone });
}
console.log(`${teams.length} teams (${saved.applies}), ${topics.size} topics and ${groups.size} consumer groups on ${clusters.length} clusters`);
