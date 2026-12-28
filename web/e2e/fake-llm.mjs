// A scripted OpenAI-compatible endpoint for the Playwright tests of the
// assistant: it answers from keywords of the last question, and from the
// result of the tool it asked for. Deterministic, without a model. Asked for
// a stream, it sends server-sent events, the text in pieces a moment apart.
import { createServer } from 'node:http';

// serve.sh gives the port (KONCIERGE_E2E_PORT_BASE + 102, see ports.ts); alone, the same default.
const port = Number(process.env.FAKE_LLM_PORT ?? Number(process.env.KONCIERGE_E2E_PORT_BASE ?? 18094) + 102);
const pause = (ms) => new Promise((r) => setTimeout(r, ms));

const say = (content) => ({ role: 'assistant', content });
const call = (name, args) => calls([[name, args]]);
const calls = (list) => ({ role: 'assistant', content: '', tool_calls: list.map(([name, args], i) => ({ id: `call-${name}-${i}`, type: 'function', function: { name, arguments: JSON.stringify(args) } })) });

// The charts (assistant-charts.spec.ts): the tools of the server read the simulated cluster and give each chart an id; the
// answer places it with the marker, written in pieces that cut the marker in two, as a model streams it. Nothing is written
// by hand here but the words around the markers: the points and the bars are those of the tools.
const chartTools = {
  line: ['history', { cluster: 'demo', measure: 'group_lag', object: 'analytics', from: '-30m' }],
  rate: ['history', { cluster: 'demo', measure: 'topic_rate', object: 'clickstream', from: '-30m' }],
  // The same curve over 24 h, up to now: the one that carries a pin (dashboard lot 4c).
  pin: ['history', { cluster: 'demo', measure: 'group_lag', object: 'analytics', from: '-24h' }],
  bars: ['activity', { cluster: 'demo', of: 'topics', from: '-1h', limit: 5 }],
  groups: ['activity', { cluster: 'demo', of: 'groups', from: '-1h' }],
  // The flow from the topics to a broker (v37): the 5 topics it leads the most partitions of, the others counted. No group of the
  // cluster demo reads two topics or more, so no flow of a group is deposited there.
  flowBroker: ['broker_detail', { cluster: 'demo', broker: 1 }],
  // The flow toward a group: none of the groups of demo reads two topics; orders-enricher of the cluster streams reads four, late.
  flowGroup: ['group_detail', { cluster: 'streams', group: 'orders-enricher' }],
};
// The compared curves (v26): the tool `compare` reads two to four series of the simulated cluster, as history does for one. The
// demo has fifteen minutes of past, so a series read a week back has nothing stored: the legend says it.
const rateOf = (object, extra = {}) => ({ cluster: 'demo', measure: 'topic_rate', object, ...extra });
const compareCalls = {
  two: { series: [rateOf('clickstream'), rateOf('orders')], from: '-30m' },
  missing: { series: [rateOf('clickstream'), rateOf('orders'), rateOf('clickstream', { shift: '7d' })], from: '-30m' },
  four: { series: [rateOf('clickstream'), rateOf('orders'), { cluster: 'demo', measure: 'group_read', object: 'billing', topic: 'orders' }, { cluster: 'demo', measure: 'group_read', object: 'analytics', topic: 'clickstream' }], from: '-30m' },
  hidden: { series: [rateOf('clickstream'), { cluster: 'nowhere', measure: 'topic_rate', object: 'clickstream' }], from: '-30m' },
};
// open_screen with the steps of an explanation of the Flow (assistant-guide.spec.ts).
const explainSteps = {
  cluster: 'demo',
  screen: 'flow',
  steps: [{ zone: 'resume' }, { zone: 'ecrit', object: 'orders', say: 'Orders reçoit le plus d’écritures.' }, { zone: 'colonne', say: 'Le conseil est ici.' }],
};
/** The tool messages that end the conversation: the results of the last round of calls. */
function lastResults(messages) {
  const out = [];
  for (let i = messages.length - 1; i >= 0 && messages[i].role === 'tool'; i--) out.unshift(messages[i].content);
  return out.map((c) => (c.startsWith('{') ? JSON.parse(c) : {}));
}
const chartIds = (results) => results.map((r) => r.chart_id).filter(Boolean);
/** A text with the markers of the charts, cut inside the first marker; the pause lets the skeleton be seen. */
function chartReply(ids, intro, outro) {
  const text = `${intro}\n\n${ids.map((id) => `[[graphique:${id}]]`).join('\n\n')}\n\n${outro}`;
  const cut = text.indexOf('[[graphique:') + 5;
  return { message: say(text), pieces: [text.slice(0, cut), text.slice(cut, cut + 9), text.slice(cut + 9)], gap: 500 };
}

// The comment on an alert (alert_comments): the system prompt carries the alert as JSON.
// It looks at the cluster, then comments with the link the tool gave it and one it invented.
function commentReply(messages) {
  const last = messages[messages.length - 1];
  if (last.role === 'tool') {
    const link = /"link":"(\/c\/[^"]+)"/.exec(last.content)?.[1] ?? '/c/banc';
    return { message: say(`Commentaire de test : la cause probable est dans les chiffres du diagnostic. À regarder : [le cluster](${link}) et [ailleurs](/c/banc/t/inventé).`) };
  }
  const alert = /<alert>\n(\{.*\})\n<\/alert>/s.exec(messages[0].content)?.[1];
  const cluster = alert ? JSON.parse(alert).cluster : 'banc';
  return { message: call('cluster_status', { cluster }) };
}

// A block of the dashboard of the cluster demo (the scenario `épingle-moi`): an indicator of the partitions of the cluster.
const directBlock = (id) => ({
  board: 'demo',
  block: { id, form: 'indicator', object: 'cluster', selection: { mode: 'names', names: ['demo'] }, measure: 'cluster_partitions', reduce: 'each', window: 'now', clusters: ['demo'] },
});

// The answer to a conversation asked of model, and how long to think before it.
function reply(messages, model) {
  if (messages[0]?.role === 'system' && messages[0].content.includes('the comment that goes with it')) return commentReply(messages);
  const last = messages[messages.length - 1];
  const asked = [...messages].reverse().find((m) => m.role === 'user')?.content.toLowerCase() ?? '';
  const slow = asked.includes('lent');
  if (last.role === 'tool') {
    // The direct (dashboard lot 4a): two blocks placed one after the other, a long pause between them, then an answer with one
    // link to a topic; the board stays open at the end of the answer, the link is only offered.
    if (asked.includes('épingle-moi')) {
      const done = messages.slice(messages.map((m) => m.role).lastIndexOf('user')).filter((m) => m.role === 'tool').length;
      if (done === 1) return { message: call('dashboard_set_block', directBlock('live2')), wait: 'direct' };
      return { message: say('Les deux blocs sont posés sur ton tableau. Pour le détail : [orders](/c/demo/t/orders).') };
    }
    // The explanation of the screen (assistant-guide): explain_screen, then the screen opened with three steps (one without say, one
    // on one object), then the conclusion. The model says what the figures are; the zones are those of the registry.
    if (asked.includes('explique cet écran') || asked.includes('expliquez-moi')) {
      // The screen looked at first (not named), the Flow when it is another one; the steps are zones that the tool gave, else it is told.
      if (!last.content.startsWith('{')) return { message: say(`Échec : ${last.content}`) };
      const read = JSON.parse(last.content);
      if (read.opened || read.guide) return { message: say('Le résumé, les topics écrits et la colonne de droite sont éclairés.') };
      if (read.explanation !== 'flux') return { message: call('explain_screen', { screen: 'flow', view: 'flux' }) };
      const zones = read.zones.map((z) => z.zone);
      if (!explainSteps.steps.every((s) => zones.includes(s.zone))) return { message: say(`Échec : ${zones.join(', ')}`) };
      return { message: call('open_screen', explainSteps) };
    }
    if (!last.content.startsWith('{')) return { message: say(`Échec : ${last.content}`) };
    // The charts: one chart, or several in one round of calls. Only for the questions about a chart: the tools that list or
    // rank (list_topics...) give a chart_id to any question, and the other answers do not place it.
    const ids = /courbe|barres|graphique|flux/.test(asked) ? chartIds(lastResults(messages)) : [];
    if (ids.length > 1) return chartReply(ids, 'Voici les graphiques que j’ai lus :', 'Chacun vient de l’outil, rien n’est écrit à la main.');
    if (ids.length === 1) return chartReply(ids, 'Voici ce que Koncierge a lu :', 'Le dernier relevé est sous le graphique.');
    const data = JSON.parse(last.content);
    // The rights of a resource, and a plan of ACLs: the count, and the link of the screen where the person confirms.
    if (data.resource && data.principals) return { message: say(`${data.principals_total} principaux ont des droits sur ${data.resource}.`) };
    if (data.kind === 'acl.create' || data.kind === 'acl.delete') return { message: say(`Le plan est prêt : [l’écran Sécurité](${data.link}). À vous de confirmer.`) };
    // The registry and Connect: the subjects of a topic, and the task of a connector that failed, with the start of its trace.
    if (data.topic && Array.isArray(data.subjects))
      return { message: say(`${data.topic} est écrit avec ${data.subjects.map((s) => s.subject).join(' et ')} : [le topic](${data.link}).`) };
    if (data.connector && Array.isArray(data.tasks)) {
      const failed = data.tasks.find((t) => t.failure);
      return { message: say(`Le connecteur [${data.connector}](${data.link}) ${failed ? `échoue : ${failed.failure}` : 'ne montre aucune tâche en échec'}.`) };
    }
    // The guide found notes of the organization: each cited with the link the tool gave.
    if (data.notes?.items?.length) return { message: say(`Une fiche de l’organisation en parle : ${data.notes.items.map((n) => `[${n.title}](${n.link})`).join(' et ')}.`) };
    // A list opened with its filters: the answer says how many items it holds, as the tool gave it.
    if (data.opened && typeof data.total === 'number') return { message: say(`Voici la liste : ${data.total} éléments.`) };
    if (data.opened && data.screen === 'topic') return { message: say('Deux groupes lisent orders : billing et analytics.') };
    if (data.opened) return { message: say('Voici les disques du broker 1.') };
    if (data.topics?.length) {
      const text = slow
        ? `Après examen, le plus gros topic est [${data.topics[0].name}](${data.topics[0].link}), devant [${data.topics[1].name}](${data.topics[1].link}). Il porte l’essentiel des données du cluster.`
        : `Le plus gros topic est [${data.topics[0].name}](${data.topics[0].link}).`;
      return { message: say(text), chunks: slow ? 4 : 2, gap: slow ? 700 : 50 };
    }
    if (data.clusters?.length) return { message: say(`Tout va bien sur [${data.clusters[0].name}](${data.clusters[0].link}).`) };
    return { message: say('Je n’ai rien trouvé.') };
  }
  const q = last.content.toLowerCase();
  if (q.includes('erreur')) return null;
  if (q.includes('explique cet écran') || q.includes('expliquez-moi')) return { message: call('explain_screen', {}) };
  if (q.includes('épingle-moi')) return { message: call('dashboard_set_block', directBlock('live1')) };
  // Charts: a curve, bars, four at once (the answer shows three), and a marker that no tool gave.
  if (q.includes('quatre graphiques')) return { message: calls([chartTools.line, chartTools.rate, chartTools.bars, chartTools.groups]) };
  if (q.includes('graphique inconnu')) return { message: say('Voici la tendance.\n\n[[graphique:zz9q]]\n\nRien d’autre à signaler.') };
  // The forms near a marker, which no tool gave either: the keyword in English, an id of eight characters, a closing
  // bracket missing, in the middle of a sentence or at the end of a line; written in small chunks.
  if (q.includes('marqueurs voisins'))
    return {
      message: say('Voici la tendance.\n\n[[chart:ab12cd34]]\n\n[[graphique:zz9q]\n\nIci [[chart:zz9q]] et là [[graphique:payments-settle]] puis [[chart:zz9q fin de ligne.\n\n[[chart:zz9q\n\nRien d’autre à signaler.'),
      chunks: 40,
      gap: 15,
    };
  // The comparisons: two series, one read a week back (nothing stored), four, and a cluster that is not known.
  if (q.includes('compare')) {
    const which = ['quatre', 'période', 'inconnu'].find((w) => q.includes(w));
    return { message: call('compare', compareCalls[{ quatre: 'four', période: 'missing', inconnu: 'hidden' }[which] ?? 'two']) };
  }
  // A regrouping (v26): the brokers of the simulated cluster by rack, with the rate each rack is produced (an estimate: no agent).
  if (q.includes('par rack')) return { message: call('list_brokers', { cluster: 'demo', group_by: 'rack' }) };
  // The flow toward a broker: before the word topic, which the question may carry.
  if (q.includes('flux du groupe')) return { message: call(...chartTools.flowGroup) };
  if (q.includes('flux du broker')) return { message: call(...chartTools.flowBroker) };
  if (q.includes('barres')) return { message: call(...chartTools.bars) };
  if (q.includes('courbe à épingler')) return { message: call(...chartTools.pin) };
  if (q.includes('courbe')) return { message: call(...chartTools.line) };
  // A long answer with one link, and links a model wrote itself.
  if (q.includes('longue'))
    return { message: say(`${'Le cluster demo tient bien ; ses topics sont répartis sur ses racks. '.repeat(10)}Voir [orders](/c/demo/t/orders).`) };
  if (q.includes('invent')) return { message: say('Voir [orders](/c/demo/topic/orders), [le broker](/c/demo/broker/1) et [le cluster](/c/demo).') };
  // Which model answers, and how many answers it was shown.
  if (q.includes('qui es-tu')) return { message: say(`Je suis ${model}, après ${messages.filter((m) => m.role === 'assistant').length} réponse.`) };
  if (q.includes('piège'))
    return { message: say('<img src=x onerror="window.pwned=1"> Voir [ailleurs](https://evil.example/x), [là](/.//evil.example/y), [encore](/..//evil.example) et [ici]( /c/demo ).') };
  // Four columns, long names and big numbers, in the narrow panel. No word of a change made ("supprimé"): with "tableau" in the
  // question, the server would take it for a change of the dashboard and ask again.
  if (q.includes('large tableau'))
    return { message: say('| Consumer group | Lag | Âge du plus ancien non lu | Cause |\n|---|---:|---|---|\n| [legacy-order-importer](/c/demo/t/orders) | 1 859 677 | 12 j 22 h | Arrêté : 853 214 messages perdus par la rétention |\n| fraud-scoring-consumer | 40 126 | 18 min | Lit 34,5 msg/s pour 36,5 produits |') };
  if (q.includes('tableau'))
    return {
      message: say(
        'Deux topics sont lus par plusieurs groupes :\n\n| Topic | Groupes | Retard |\n|---|---|---:|\n| [orders](/c/demo/t/orders) | billing, analytics | 333 |\n| clickstream | clickstream-agg | 500 |\n\n```\nkafka-consumer-groups.sh --describe --group billing\n```',
      ),
    };
  // The lists opened with their filters (assistant-lists.spec.ts); the last one asks for a value that means nothing.
  if (q.includes('liste des topics sans lecteur')) return { message: call('open_screen', { cluster: 'banc', screen: 'topics', readers: 'none', min_bytes: 1 }) };
  if (q.includes('liste des groupes en retard')) return { message: call('open_screen', { cluster: 'banc', screen: 'groups', min_lag: 100 }) };
  if (q.includes('liste des acl de sales')) return { message: call('open_screen', { cluster: 'banc', screen: 'acls', team: 'sales' }) };
  if (q.includes('liste des topics en alerte')) return { message: call('open_screen', { cluster: 'banc', screen: 'topics', health: 'warn' }) };
  if (q.includes('disques')) return { message: call('open_screen', { cluster: 'demo', screen: 'broker', broker: 1, highlight: 'disks' }) };
  if (q.includes('lisent')) return { message: call('open_screen', { cluster: 'demo', screen: 'topic', topic: 'orders', highlight: 'flow' }) };
  // The security: who may write to orders, then an ACL of a consumer prepared for the person to confirm.
  if (q.includes('qui peut écrire')) return { message: call('access', { cluster: 'atelier', resource: 'topic:orders' }) };
  if (q.includes('droit de lecture'))
    return { message: call('plan_acl', { cluster: 'atelier', recipe: 'consumer', principal: 'e2e-assistant', topic: 'orders', group: 'e2e-assistant-group' }) };
  // The Schema Registry and Kafka Connect of atelier: which schema a topic has, and why a connector fails.
  if (q.includes('schéma')) return { message: call('schemas', { cluster: 'atelier', topic: 'orders' }) };
  if (q.includes('connecteur')) return { message: call('connectors', { cluster: 'atelier', connector: 'audit-sink' }) };
  // The notes of the organization: the guide looks for the word of the notes of assistant-notes.spec.ts.
  if (q.includes('fiche')) return { message: call('guide', { query: 'rotaz6c' }) };
  if (q.includes('topic')) return { message: call('list_topics', { cluster: 'demo', limit: 3 }), wait: slow ? 1200 : 0 };
  if (q.includes('va bien')) return { message: call('list_clusters', {}) };
  return { message: say('Je ne sais pas.') };
}

async function stream(res, { message, chunks = 2, gap = 50, pieces }) {
  res.writeHead(200, { 'Content-Type': 'text/event-stream' });
  const send = (v) => res.write(`data: ${JSON.stringify(v)}\n\n`);
  const text = message.content;
  // The pieces given, or the text in equal parts.
  const parts = pieces ?? Array.from({ length: text ? chunks : 0 }, (_, i) => text.slice(Math.floor((i * text.length) / chunks), Math.floor(((i + 1) * text.length) / chunks)));
  for (const piece of parts) {
    send({ choices: [{ delta: { content: piece } }] });
    await pause(gap);
  }
  (message.tool_calls ?? []).forEach((tc, index) =>
    send({ choices: [{ delta: { tool_calls: [{ index, id: tc.id, type: 'function', function: { name: tc.function.name, arguments: tc.function.arguments } }] } }] }),
  );
  send({ choices: [], usage: { prompt_tokens: 100, completion_tokens: 10 } });
  res.end('data: [DONE]\n\n');
}

// The gates: a turn waits on a gate until a request releases it, or, for safety only (not an assertion), 60 s. A gate is
// closed again once consumed.
const open = new Set();
const waiting = new Map();
function release(name) {
  const resolve = waiting.get(name);
  if (resolve) resolve();
  else open.add(name);
}
function gate(name) {
  if (open.delete(name)) return Promise.resolve();
  return new Promise((resolve) => {
    const timer = setTimeout(done, 60_000);
    function done() {
      clearTimeout(timer);
      waiting.delete(name);
      resolve();
    }
    waiting.set(name, done);
  });
}

createServer((req, res) => {
  let body = '';
  req.on('data', (c) => (body += c));
  req.on('end', async () => {
    // What serve.sh reads to know that it is this script, and not another one, that answers on the port.
    if (req.method === 'GET' && req.url === '/ready') {
      res.writeHead(200).end('fake-llm');
      return;
    }
    // The release of a gate (GET /release/<name>): a turn that waits on it goes on. A release that comes first counts.
    if (req.method === 'GET' && req.url?.startsWith('/release/')) {
      release(decodeURIComponent(req.url.slice('/release/'.length)));
      res.writeHead(200).end('released');
      return;
    }
    // A Schema Registry that refuses every request (v29, lot A1): `flotte` declares it, and its problem registry_unreachable is
    // the one of a registry that is joined and not usable.
    if (req.url?.startsWith('/registry/')) {
      res.writeHead(401, { 'Content-Type': 'application/json' }).end(JSON.stringify({ error_code: 40101, message: 'Unauthorized' }));
      return;
    }
    if (req.method !== 'POST' || req.url !== '/v1/chat/completions') {
      res.writeHead(404).end();
      return;
    }
    const asked = JSON.parse(body);
    const out = reply(asked.messages, asked.model);
    if (!out) {
      res.writeHead(503, { 'Content-Type': 'application/json' }).end(JSON.stringify({ error: { message: 'model overloaded' } }));
      return;
    }
    await (typeof out.wait === 'string' ? gate(out.wait) : pause(out.wait ?? 0));
    if (asked.stream) {
      await stream(res, out);
      return;
    }
    res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ choices: [{ message: out.message }], usage: { prompt_tokens: 100, completion_tokens: 10 } }));
  });
}).listen(port, '127.0.0.1');
