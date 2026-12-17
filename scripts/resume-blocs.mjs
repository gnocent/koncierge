#!/usr/bin/env node
// Proof that nothing of the former Summary of a topic sheet is lost when its blocks are spread over three panes (v0.38, lot 3).
//   node scripts/resume-blocs.mjs           table block -> pane -> found or missing
//   node scripts/resume-blocs.mjs --check   same, exit 1 when a block is missing (red until the switch, green after)
//   node scripts/resume-blocs.mjs group [--check]   same for the former Summary of a group page (v0.39, lot 3)
//   node scripts/resume-blocs.mjs broker [--check]  same for the former Summary of a broker sheet (v0.40, lot 3)
// The list is fixed here, not deduced from the code. A block is found when every one of its strings
// is in at least one of its files; a file that does not exist holds nothing (not an error).
// An identifier rendered by a child component is searched as the name of that component, said in the label.
// Plain Node, no dependency.
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const dir = 'web/src/pages/topic/';

const DESC = ['Description', 'DescPlacement', 'DescSettings'].map((f) => `${dir}${f}.svelte`);
const HIST = [`${dir}Activity.svelte`, `${dir}Curves.svelte`];
const ACT = ['Summary', 'Fil', 'FilBand', 'Identity'].map((f) => `${dir}${f}.svelte`);

/** [name, pane, files, strings that must all be found] */
export const blocks = [
  ['Flow block', 'Description', DESC, ['topic-flow-block']],
  ['Flow instant', 'Description', DESC, ['topic-flow-instant']],
  ['Flow panel (component FlowPanel)', 'Description', DESC, ['FlowPanel']],
  ['Readers', 'Description', DESC, ['topic-readers']],
  ['Reader of a group (prefix)', 'Description', DESC, ['topic-reader-']],
  ['Readers fallback on topic.groups', 'Description', DESC, ['topic.groups']],
  ['No-reader message (topic.noReader)', 'Description', DESC, ['topic.noReader']],
  ['Declared by', 'Description', DESC, ['topic-declared-by']],
  ['Connector mentions (component ConnectorMentions)', 'Description', DESC, ['ConnectorMentions']],
  ['Catalog (component TopicCatalog)', 'Description', DESC, ['TopicCatalog']],

  ['Log block', 'Historique', HIST, ['topic-log-block']],
  ['Log strip (component TimeStrip)', 'Historique', HIST, ['TimeStrip']],
  ['Profile block', 'Historique', HIST, ['topic-profile-block']],
  // The profile follows the period now (no « does not follow » note): 'topic-profile-fixed' is no longer a block.

  ['Shortcuts', 'Activité', ACT, ['topic-shortcuts']],
  ['Critical mark (component CriticalMark)', 'Activité', ACT, ['CriticalMark']],
  ['Link to the flow', 'Activité', ACT, ['data-testid="topic-flow"']],
  ['Link to the brokers', 'Activité', ACT, ['topic-brokers']],
  ['Link to the alerts', 'Activité', ACT, ['topic-alerts']],
  ['Mute note', 'Activité', ACT, ['topic-mute-note']],
  ['Band', 'Activité', ACT, ['topic-indicators']],
  ['Band marks (prefix)', 'Activité', ACT, ['topic-mark-']],
  ['Band links (prefix)', 'Activité', ACT, ['topic-go-']],
  ['Tile produced', 'Activité', ACT, ['topic-produced']],
  ['Tile produced, trend', 'Activité', ACT, ['topic-produced-trend']],
  ['Tile produced, spark', 'Activité', ACT, ['topic-produced-spark']],
  ['Tile read', 'Activité', ACT, ["'topic-read'"]],
  ['Tile lag', 'Activité', ACT, ['topic-lag']],
  ['Tile kept', 'Activité', ACT, ['topic-kept']],
  ['Tile copy size', 'Activité', ACT, ['topic-copy-size']],
  ['Tile partitions figure', 'Activité', ACT, ['topic-partitions-figure']],
  ['Facts', 'Activité', ACT, ['topic-facts']],
  ['Facts: retention', 'Activité', ACT, ['topic-retention']],
  ['Facts: last message', 'Activité', ACT, ['topic-last-message']],
  ['Facts: live head', 'Activité', ACT, ['topic-head-live']],
];

const gdir = 'web/src/pages/group/';
const gf = (...n) => n.map((f) => `${gdir}${f}.svelte`);
const GDESC = gf('Description', 'DescAssign', 'DescSettings');
const GLAG = gf('LagFigures');
const GACT = gf('Fil', 'FilBand', 'Identity', 'FluxSplit');
const GTOP = ['web/src/pages/Group.svelte'];

/** Same format as `blocks`, for the group page. Files null: proved by e2e, not counted. */
export const groupBlocks = [
  // The flow keeps its state in Group.svelte (snippet flowSection) and is rendered by the Description, which receives it: two proofs.
  ['Flow of the group, handed to the Description (snippet flowSection of Group.svelte, component GroupSankey)', 'Description', GTOP, ['group-flow-view', 'group-flow-block', 'group-flowchart', 'GroupSankey', 'data-testid="group-flow"', 'flow={flowSection}']],
  ['Flow of the group, rendered by the Description', 'Description', GDESC, ['{@render flow()}']],
  ['Roles, clients, mentions (GroupRoles, ClientsFacts, ConnectorMentions, StreamMention)', 'Description', GDESC, ['group-summary-lines', 'GroupRoles', 'ClientsFacts', 'ConnectorMentions', 'StreamMention']],
  ['Static members gone, reprocessing (StaticGone)', 'Description', GDESC, ['StaticGone', 'group-reprocess']],

  ['Figures band', 'Retard', GLAG, ['group-members-figure', 'group-lag', 'group-behind', 'group-catchup', 'group-slope', 'group-retention-left', 'group-last-commit', 'group-read']],
  ['Verdict, healthy', 'Retard', GLAG, ['group-verdict']],

  ['Band', 'Activité', GACT, ['group-summary-band', 'group-summary-']],

  ['Coordinator lost', 'Activité (au-dessus du fil)', GTOP, ['group-coord-lost']],
  ['Blocked partitions', 'Activité (au-dessus du fil)', GTOP, ['group-blocked', 'group-blocked-text', 'group-blocked-others', 'group-blocked-skip', 'group-blocked-see']],
  ['Verdict, not healthy', 'Activité (au-dessus du fil)', GTOP, ['group-verdict']],
  ['Manual management', 'Activité (au-dessus du fil)', GTOP, ['group-manual-banner']],
  ['Rebalances banner (component GroupRebalances, part banner)', 'Activité (au-dessus du fil)', GTOP, ['GroupRebalances']],

  ['Rebalances (count, history)', 'Historique (e2e)', null, ['group-rebalances', 'group-rebalances-count', 'group-rebalances-history']],
];

const bdir = 'web/src/pages/broker/';
const bf = (...n) => n.map((f) => `${bdir}${f}.svelte`);
const BACT = bf('FilBand', 'Identity', 'Fil');
const BDESC = bf('Description', 'DescWhere', 'DescLoad', 'DescSettings', 'DescFlow', 'DescGoto');
const BHEALTH = bf('HealthFigures');

/** Same format as `blocks`, for the sheet of a broker. Summary.svelte is in no list: everything is there before the switch, the proof would be empty. */
export const brokerBlocks = [
  ['Band', 'Activité', BACT, ['broker-indicators']],
  ['Tile leaders', 'Activité', BACT, ['broker-leaders']],
  ['Tile out of ISR', 'Activité', BACT, ['broker-out-of-isr']],
  ['Tile disk', 'Activité', BACT, ['broker-disk']],
  ['Tile produced', 'Activité', BACT, ['broker-produced']],
  ['Tile read', 'Activité', BACT, ['broker-read']],
  ['Identity (component BrokerIdentity and its parts)', 'Description', BDESC, ['BrokerIdentity']],

  ['Led lag tile', 'Santé', BHEALTH, ['broker-led-lag']],
  ['Figures CPU, RAM', 'Santé', BHEALTH, ['broker-cpu', 'broker-ram']],
  ['Figure deleted', 'Santé', BHEALTH, ['broker-deleted']],

  ['Flow block', 'Description', BDESC, ['broker-flow-block']],
  ['Flow states', 'Description', BDESC, ['broker-flow-error', 'broker-flow-loading', 'broker-flow-empty']],
  ['Flow (component BrokerFlow)', 'Description', BDESC, ['BrokerFlow']],
  ['Flow panel (component FlowPanel)', 'Description', BDESC, ['FlowPanel']],
  ['Where it is', 'Description', BDESC, ['broker-where', 'broker-where-rack', 'broker-where-machine', 'broker-where-more', 'broker-where-more-blades', 'broker-where-roles']],
  ['Where it is, machines and blades (prefixes)', 'Description', BDESC, ['broker-where-machine-', 'broker-where-blade-']],
  ['Go and see', 'Description', BDESC, ['broker-goto', 'broker-go-replicas', 'broker-go-health', 'broker-go-restarts', 'broker-go-activity', 'broker-go-version']],
  ['Go and see, to the topology', 'Description', BDESC, ['broker-to-topology']],
];

const args = process.argv.slice(2);
const mode = args.includes('group') ? 'group' : args.includes('broker') ? 'broker' : 'topic';
const list = { group: groupBlocks, broker: brokerBlocks, topic: blocks }[mode];
const panes = { group: ['Description', 'Retard', 'Activité', 'Activité (au-dessus du fil)', 'Historique (e2e)'], broker: ['Activité', 'Description', 'Santé'], topic: ['Description', 'Historique', 'Activité'] }[mode];

const cache = new Map();
const text = (f) => {
  if (!cache.has(f)) {
    const p = join(root, f);
    cache.set(f, existsSync(p) ? readFileSync(p, 'utf8') : '');
  }
  return cache.get(f);
};

/** The strings of a block that none of its files holds. */
export const lacking = (files, strings) => strings.filter((s) => !files.some((f) => text(f).includes(s)));

const rows = list.map(([name, pane, files, strings]) => ({ name, pane, e2e: !files, miss: files ? lacking(files, strings) : [] }));
const w = Math.max(...rows.map((r) => r.name.length));
const wp = Math.max(...rows.map((r) => r.pane.length));
for (const r of rows) console.log(`${r.name.padEnd(w)}  ${r.pane.padEnd(wp)}  ${r.e2e ? 'e2e (not counted)' : r.miss.length ? `MISSING (${r.miss.join(', ')})` : 'found'}`);
const counted = rows.filter((r) => !r.e2e);
const bad = counted.filter((r) => r.miss.length);
for (const pane of panes) {
  const p = counted.filter((r) => r.pane === pane);
  if (p.length) console.log(`resume-blocs: ${pane}: ${p.filter((r) => !r.miss.length).length}/${p.length} found`);
}
console.log(`resume-blocs: ${bad.length ? 'FAILED' : 'ok'} (${counted.length} block(s), ${bad.length} missing)`);
if (args.includes('--check')) process.exit(bad.length ? 1 : 0);
