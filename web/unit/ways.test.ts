// What a link of the column on the right says comes from its address alone. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { test } from 'node:test';
import { arrival, isKeep, type Words } from '../src/lib/ways.ts';

const dir = new URL('../src/lib/i18n/', import.meta.url);
const fr: Record<string, string> = {};
for (const f of readdirSync(dir)) Object.assign(fr, (await import(new URL(f, dir).href)).fr);
const words: Words = (key, vars = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replace(`{${k}}`, String(v)), fr[key] ?? `?${key}`);

const P = '/c/kafka-prod-par1';
const T = `${P}/t/payments.authorized.v1`;
const G = `${P}/g/fraud-scoring-consumer`;
// [address, what it says, page in view (the topic when left out)]: « icon|name|grey ».
const cases: [string, string, string?][] = [
  [P, 'broker|Vue physique'],
  [`${P}?lu=broker%3A3`, 'broker|Vue physique'],
  [`${P}?by=exchanges`, 'broker|Échanges|entre racks'],
  [`${P}/b/3`, 'broker|Broker 3'],
  [`${P}/b/1?tab=summary`, 'broker|Activité|du broker 1'],
  [`${P}/b/3?tab=health`, 'gauge|Santé', `${P}/b/3`],
  [`${P}/b/3?tab=replicas&q=web.clickstream.raw.v1`, 'copies|Réplicas|du broker 3'],
  ['/c/kafka-upgrade-01/b/12?tab=config', 'configuration|Réglages', '/c/kafka-upgrade-01/b/12'],
  ['/c/kafka-upgrade-01/b/12?tab=restarts', 'stopwatch|Redémarrages|du broker 12'],
  [`${P}/b/3?view=topics`, 'broker|Broker 3'],
  [`${P}/m/kafka-par1-a?pane=health`, 'gauge|Santé|de la machine'],
  [`${P}/m/kafka-par1-a?pane=health`, 'gauge|Santé', `${P}/m/kafka-par1-a`],
  [`${P}/m/kafka-par1-a?pane=activity`, 'machine|Activité|de la machine'],
  [`${P}/m/kafka-par1-a`, 'machine|Machine'],
  [`${P}/rack/par1-c`, 'rack|Rack par1-c'],
  [T, 'cylinder|Topic'],
  ['/c/kafka-share-01/t/__consumer_offsets?at=1798144775397', 'cylinder|Topic'],
  [`${P}/t/audit.user-actions.v1?tab=messages`, 'messages|Messages'],
  [`${P}/t/web.clickstream.raw.v1?tab=partitions&partition=0&broker=3`, 'copies|Partitions'],
  [`${T}?tab=config&view=batches`, 'configuration|Configuration'],
  [`${T}?tab=activity`, 'curve|Historique'],
  [`${T}?tab=activity&view=curves&partition=2`, 'curve|Courbes'],
  [`${T}?tab=activity&view=history`, 'curve|Évolution du placement'],
  // An old address says the screen where it leads now.
  [`${T}?tab=placement&partition=0`, 'copies|Partitions'],
  [G, 'people|Consumer group'],
  [`${G}?view=description`, 'overview|Description'],
  [`${G}?lu=host%3A10.209.61.153&view=topics`, 'hourglass|Retard'],
  [`${G}?view=flow`, 'flow|Activité'],
  [`${G}?view=members`, 'people|Membres'],
  [`${G}?view=access`, 'configuration|Réglages'],
  [`${G}/t/payments.authorized.v1`, 'hourglass|Retard|sur ce topic'],
  [`${P}/org`, 'folder|Familles'],
  [`${P}/org?tab=topics&family=orders.created&by=lag`, 'cylinder|Topics'],
  [`${P}/org?tab=groups&as=table&broker=3`, 'people|Consumer groups'],
  [`${P}/org?tab=groups&by=host&lu=host%3A10.209.61.153`, 'people|Consumer groups|par machine'],
  [`${P}/org?tab=groups&by=broker&lu=broker%3A1`, 'people|Consumer groups|par broker'],
  [`${P}/org?tab=teams&lu=team%3APaiement`, 'team|Équipes'],
  [`${P}/org?tab=notes&q=User%3Aops`, 'note|Fiches'],
  [`${P}/messages?topic=payments.authorized.v1&partition=2`, 'messages|Messages'],
  [`${P}/schemas?subject=payments.authorized.v1-value`, 'schema|Schéma'],
  [`${P}/schemas`, 'schema|Schémas'],
  ['/c/streams33/streams', 'streams|Streams'],
  ['/c/streams33/streams/orders-enricher', 'streams|Application Streams'],
  [`${P}/connect`, 'plug|Connect'],
  ['/c/kafka-analytics-01/connect/main/s3-sink-clickstream', 'plug|Connecteur'],
  [`${P}/flow?family=audit.user`, 'flow|Flux'],
  [`${P}/flow?topic=payments.authorized.v1&view=physical`, 'flow|Flux|par broker'],
  [`${P}/alerts`, 'bell|Alertes'],
  [`${P}/alerts?silence=cluster&object=audit-archiver-consumer`, 'bell|Alertes'],
  [`${P}/alerts?a=318`, 'bell|Alerte'],
  [`${P}/alerts?view=history`, 'bell|Historique|d’alerte'],
  [`${P}/alerts?view=rules`, 'bell|Règles|d’alerte'],
  [`${P}/alerts?view=channels`, 'bell|Canaux|d’alerte'],
  [`${P}/alerts?view=rules&edit=retard-scoring-fraude`, 'bell|Règle|d’alerte'],
  [`${P}/alerts?view=rules&new=1&metric=broker.bytes_in&scope=broker&object=3`, 'bell|Alerter'],
  [`${P}/events?subject=3&of=broker&win=24h`, 'events|Événements'],
  [`${P}/operations?declare=1&block=declared`, 'operations|Opérations'],
  [`${P}/moves`, 'reassign|Réassignations'],
  [`${P}/spread?b=3`, 'balance|Écarts'],
  [`${P}/compare?from=1&to=2`, 'events|Comparer deux dates'],
  [`${P}/journal`, 'journal|Journal'],
  [`${P}/approvals?approval=3&as=table`, 'stamp|Approbations'],
  ['/c/kafka-prod-ams1/replays?job=3', 'replay|Rejeux'],
  [`${P}/security?tab=users&q=ops`, 'shield|Comptes'],
  [`${P}/security?tab=acls&type=topic`, 'shield|ACL'],
  [`${P}/security?tab=quotas`, 'shield|Quotas'],
  [`${P}/security?by=account&open=p%3AUser%3Areporting`, 'shield|Sécurité'],
  ['/settings?view=versions&version=4', 'configuration|Réglages'],
  ['/koncierge/rights', 'shield|Droits de Koncierge'],
  ['/koncierge/health', 'gauge|Santé de Koncierge'],
  ['/courriers?draft=3', 'mail|Courriers'],
  ['/audit', 'gesture|Journal d’audit'],
  ['/dashboard', 'chart-bars|Mon tableau'],
  ['/clusters/new', 'cluster|Ajouter un cluster'],
  // An address no screen answers says so without failing.
  ['/api/v1/settings/export?scope=settings&version=3', 'chain|Ouvrir'],
  [`${P}/t/%E0%A4%A`, 'chain|Ouvrir'],
];

test('each arrival has one name and one drawing', () => {
  const said = cases.map(([href, , here]) => {
    const a = arrival(href, here ?? T, words);
    return `${href} → ${[a.icon, a.name, a.more].filter(Boolean).join('|')}`;
  });
  assert.deepEqual(said, cases.map(([href, want]) => `${href} → ${want}`));
});

test('a link that writes a rule keeps an eye, it is not a view', () => {
  assert.equal(isKeep(`${P}/alerts?view=rules&new=1&scope=topic&object=a`), true);
  assert.equal(isKeep(`${P}/alerts?view=rules`), false);
});
