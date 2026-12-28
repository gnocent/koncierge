// Something to show on the screens of operations, replays, approvals, mails, audit and alert rules of a demo server, through the
// product's own API only. Each part does nothing when what it makes is already there.
// Usage: KONCIERGE_PASSWORD=… node scripts/demo-activite.mjs <address> operations|replays|moves|approvals|mails|rules ...
// The server needs: the accounts `ops` (super administrator), `sofia` and `marc` (operators) with that password; a cluster of the
// preset `restarts` (operations, started a minute ago at most); `actions.approval: [offsets, security]` on the first cluster and
// `[topics]` on the second; `alerts.mail` set on scripts/demo-smtp.mjs; the teams of scripts/demo-organisation.mjs (mails).
const [base, ...parts] = process.argv.slice(2);
if (!base || !process.env.KONCIERGE_PASSWORD || !parts.length) {
  console.error('usage: KONCIERGE_PASSWORD=… node scripts/demo-activite.mjs <address> operations|replays|moves|approvals|mails|rules ...');
  process.exit(2);
}

async function signIn(name) {
  let cookie = '';
  let csrf = '';
  async function call(method, path, body) {
    const headers = { cookie, 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf };
    if (body) headers['Content-Type'] = 'application/json';
    const r = await fetch(`${base}/api/v1${path}`, { method, headers, body: body && JSON.stringify(body) });
    const text = await r.text();
    if (!r.ok) throw new Error(`${name}: ${method} ${path}: ${r.status} ${text.slice(0, 300)}`);
    const set = r.headers.getSetCookie().map((c) => c.split(';')[0]);
    if (set.length) cookie = set.join('; ');
    return text ? JSON.parse(text) : undefined;
  }
  await call('POST', '/login', { name, password: process.env.KONCIERGE_PASSWORD });
  csrf = (await call('GET', '/session')).csrf ?? '';
  return call;
}
const [ops, sofia, marc] = [await signIn('ops'), await signIn('sofia'), await signIn('marc')];
const clusters = (await ops('GET', '/clusters')).items.map((c) => c.id);
const [first, second] = clusters;
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
const enc = encodeURIComponent;
const names = async (cluster, type) => (await ops('GET', `/clusters/${cluster}/teams/objects?type=${type}&limit=10000`)).items.map((o) => o.name).filter((n) => !n.startsWith('_')).sort();

// The plan of an action, or nothing when the cluster as it is forbids it.
async function plan(who, cluster, body) {
  try {
    const p = await who('POST', `/clusters/${cluster}/actions/plan`, body);
    if (!p.blockers?.length) return p;
    if (body.kind !== 'topic.replay') console.log(`  forbidden: ${body.kind} ${JSON.stringify(p.blockers).slice(0, 200)}`);
  } catch (e) {
    console.log(`  skipped: ${e.message.slice(0, 200)}`);
  }
}
const execute = (who, cluster, body, p) => who('POST', `/clusters/${cluster}/actions/execute`, { ...body, fingerprint: p.fingerprint, ...(p.confirm ? { confirm: p.confirm } : {}) });

// One operation followed to its end on the restarts it sees, then one in progress.
async function operations() {
  const lab = 'restarts';
  const list = (await marc('GET', `/clusters/${lab}/operations`)).operations ?? [];
  const declare = (brokers, note, hours = 2) => marc('POST', `/clusters/${lab}/operations`, { kind: 'rolling_restart', brokers, unit: 'broker', parallel: 1, start: 0, hours, note });
  if (!list.length) {
    const { id } = await declare([3, 1], 'Redémarrage après changement de rétention');
    let units = [];
    for (let i = 0; i < 100; i++) {
      units = (await marc('GET', `/clusters/${lab}/operations/${id}`)).units;
      if (units.every((u) => u.state === 'checked' || u.state === 'worse')) break;
      await sleep(5000);
    }
    await marc('POST', `/clusters/${lab}/operations/${id}/end`);
    console.log(`operations: ${id} ended, units ${units.map((u) => `${u.unit}=${u.state}`).join(' ')}`);
  }
  if (list.length < 2) console.log(`operations: ${(await declare([2, 4, 5], 'Mise à jour de la configuration, suite', 12)).id} in progress`);
}

// A replay done and one running on the first cluster (one runs at a time), one paused on the second.
async function replays() {
  // `agos`: from how many minutes ago, the shortest first. The longest that the guardrail lets through is replayed.
  async function start(cluster, agos, until, rate) {
    for (const topic of await names(cluster, 'topic')) {
      const at = (m) => `date:${Date.now() - m * 60_000}`;
      let body;
      let p;
      for (const ago of agos) {
        const next = { kind: 'topic.replay', topic, target: topic, start: at(ago), ...(until ? { end: at(until) } : {}), ...(rate ? { rate } : {}) };
        const q = await plan(sofia, cluster, next);
        if (!q || !(q.after.partitions.reduce((n, x) => n + x.messages, 0) > 20)) break;
        [body, p] = [next, q];
      }
      if (!p) continue;
      // Read again: a longer one, refused, was counted in the meantime.
      if (agos.length > 1) p = await plan(sofia, cluster, body);
      await execute(sofia, cluster, body, p);
      return topic;
    }
    throw new Error(`no topic to replay on ${cluster}`);
  }
  const jobs = async (cluster) => (await sofia('GET', `/clusters/${cluster}/replays`)).items;
  const settled = async (cluster, state) => {
    for (let i = 0; i < 60; i++) {
      if ((await jobs(cluster)).some((j) => j.state === state)) return;
      await sleep(1000);
    }
  };
  if (!(await jobs(first)).some((j) => j.state === 'done')) {
    await start(first, [3], 2, 0);
    await settled(first, 'done');
  }
  // Under 100,000 messages, what the guardrail of the replays lets through without a warning: at one a second it lasts a day.
  if (!(await jobs(first)).some((j) => j.state === 'running')) await start(first, [200, 350, 500, 650, 800, 1000, 1400], 0, 1);
  if (!(await jobs(second)).some((j) => j.state === 'paused')) {
    await start(second, [60], 0, 2);
    await sleep(8000);
    await sofia('POST', `/clusters/${second}/replays/${(await jobs(second))[0].id}/pause`);
  }
  for (const c of [first, second]) console.log(`replays of ${c}: ${(await jobs(c)).map((j) => `${j.source}=${j.state} ${j.done_messages}/${j.messages}`).join(', ')}`);
}

// A rebalance that Koncierge leads, on the cluster of share groups, under a throttle so low that it lasts more than a day.
async function moves() {
  const cluster = 'kafka-share-01';
  if (!clusters.includes(cluster)) return;
  const jobs = async () => (await ops('GET', `/clusters/${cluster}/moves`)).items;
  if (!(await jobs()).some((j) => j.state === 'running')) {
    const body = { kind: 'placement.rebalance', rate: 32 << 10 };
    const p = await plan(ops, cluster, body);
    if (p) await execute(ops, cluster, body, p);
    await sleep(3000);
  }
  console.log(`moves of ${cluster}: ${(await jobs()).map((j) => `${j.kind}=${j.state}`).join(', ')}`);
}

// Requests of several kinds by sofia: two that wait, one approved by marc, one refused by ops.
async function approvals() {
  const all = async (c) => (await ops('GET', `/clusters/${c}/approvals?state=all`)).items;
  async function ask(cluster, body, reason) {
    const known = (await all(cluster)).find((a) => a.reason === reason);
    if (known) return known;
    const p = await plan(sofia, cluster, body);
    if (!p) return;
    await sofia('POST', `/clusters/${cluster}/actions/execute`, { ...body, fingerprint: p.fingerprint, ...(p.confirm ? { confirm: p.confirm } : {}), reason });
    return (await all(cluster))[0];
  }
  const topic = (await names(first, 'topic'))[0];
  const acl = (principal, operation) => ({ kind: 'acl.create', acls: [{ resource_type: 'topic', pattern: 'literal', name: topic, principal: `User:${principal}`, host: '*', operation, permission: 'allow' }] });
  const quota = { kind: 'quota.set', entity: [{ type: 'user', name: 'svc-reporting' }], limits: { producer_byte_rate: 1048576 } };

  const granted = await ask(first, quota, 'Le rapport de nuit sature le réseau');
  if (granted?.state === 'pending') {
    const seen = await marc('GET', `/clusters/${first}/approvals/${granted.id}`);
    const now = (seen.approval ?? seen).preview_now ?? seen.preview_now;
    await marc('POST', `/clusters/${first}/approvals/${granted.id}/approve`, { fingerprint: now.fingerprint, ...(now.confirm ? { confirm: now.confirm } : {}) });
  }
  const refused = await ask(first, acl('svc-archive', 'Write'), 'Droit d’écriture pour la reprise');
  if (refused.state === 'pending') await ops('POST', `/clusters/${first}/approvals/${refused.id}/refuse`, { reason: 'La reprise ne doit que lire : précisez le besoin.' });
  await ask(first, { kind: 'scram.upsert', user: 'svc-export', mechanism: 'SCRAM-SHA-512', iterations: 8192 }, 'Compte du nouvel export comptable');
  await ask(first, acl('svc-reporting', 'Read'), 'Nouveau tableau de bord des ventes');
  await ask(second, { kind: 'topic.create', topic: 'demo.retours-clients', partitions: 6, replication: 3 }, 'Ouverture du service de retours');
  for (const c of [first, second]) console.log(`approvals of ${c}: ${(await all(c)).map((a) => `${a.kind}=${a.state}`).join(', ')}`);
}

// Mails gone, one the relay refuses, and a draft; the teams get an address.
async function mails() {
  const section = await ops('GET', '/settings/sections/teams');
  const to = { Commandes: 'commandes@example.org', Paiement: 'refus.paiement@example.org' };
  const teams = section.value.map((t) => (to[t.name] ? { ...t, mail: { to: [to[t.name]] } } : t));
  await ops('PUT', '/settings/sections/teams', { base_version: section.base_version, comment: 'demo mail addresses', value: teams });
  const drafts = (await sofia('GET', '/messages/drafts')).items;
  async function write(subject, body, channels, send) {
    if (drafts.some((d) => d.subject === subject)) return;
    const d = await sofia('POST', '/messages/drafts', { lang: 'fr', tz: 60, template: 'free', subject, body, channels });
    if (!send) return;
    const p = await sofia('POST', `/messages/drafts/${d.id}/preview`, {});
    if (!p.token) return console.log(`mails: « ${subject} » not sent (${p.reason})`);
    try {
      await sofia('POST', `/messages/drafts/${d.id}/send`, { token: p.token });
    } catch (e) {
      console.log(`mails: « ${subject} » ${/send_failed/.test(e.message) ? 'refused by the relay' : e.message}`);
    }
  }
  await write('Maintenance des brokers jeudi soir', 'Les brokers seront redémarrés un à un jeudi à partir de 21 h. Aucune coupure attendue.', ['mail', 'team:Commandes:mail'], true);
  await write('Retard de consommation revenu à la normale', 'Le retard constaté ce matin est résorbé. Aucune perte de message.', ['mail'], true);
  await write('Reprise des paiements à vérifier', 'Merci de vérifier la reprise des traitements de paiement.', ['team:Paiement:mail'], true);
  await write('Bilan de la semaine', 'À compléter avant vendredi.', ['mail'], false);
  const sent = (await sofia('GET', '/messages/sent')).items;
  console.log(`mails: ${sent.length} lines in the journal (${sent.map((s) => s.state).join(' ')})`);
}

// A rule of the server's own, and a few gestures of other accounts for the audit.
async function rules() {
  const section = await ops('GET', '/settings/sections/alerts');
  const have = section.value?.rules ?? [];
  if (!have.some((r) => r.name === 'retard-commandes')) {
    const rule = { name: 'retard-commandes', metric: 'group.lag_messages', op: '>', value: 500, for: '2m', severity: 'warn' };
    await ops('PUT', '/settings/sections/alerts', { base_version: section.base_version, comment: 'seuil sur le retard', value: { ...section.value, rules: [...have, rule] } });
  }
  const topics = await names(second, 'topic');
  await sofia('PUT', `/clusters/${second}/topics/${enc(topics[0])}/critical`, { critical: true });
  await marc('PUT', `/clusters/${second}/topics/${enc(topics[1])}/critical`, { critical: true });
  console.log('rules: retard-commandes set');
}

const PARTS = { operations, replays, moves, approvals, mails, rules };
for (const p of parts) await PARTS[p]();
