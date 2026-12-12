// The form of the clusters of the settings: what it knows of a cluster (the keys of config.Cluster that it draws), the checks that the browser
// can make alone, and the lines that sum a cluster up (on its card, in the title of a group). Everything it does not draw (the PKCS12 stores, the
// hosts, the controllers, the collection, the retention, the families, the access, the simulation, the inline secrets) is kept as it is when
// the section is saved, and counted by the note "advanced settings".
import { num } from './format';
import { t, tn } from './i18n';

/** The keys of the YAML text of a client TLS of an ecosystem REST API (the registry, Connect, the agents) that the form draws. */
const clientTls = (at: string) => ['ca_file', 'cert_file', 'key_file', 'skip_hostname_verify'].map((k) => `${at}.${k}`);

/** What the form edits, by path with `[]` for any index (see `FormOptions.known`): the rest of a cluster is kept and counted. */
export const CLUSTER_KNOWN = [
  '[].id',
  '[].name',
  '[].environment',
  '[].bootstrap',
  '[].client_id',
  '[].principal',
  '[].tls.enabled',
  ...clientTls('[].tls'),
  '[].sasl.mechanism',
  '[].sasl.username',
  '[].sasl.password_file',
  '[].schema_registry.urls',
  '[].schema_registry.history_topic',
  '[].schema_registry.history_cluster',
  '[].schema_registry.username',
  '[].schema_registry.password_file',
  '[].schema_registry.token_file',
  ...clientTls('[].schema_registry.tls'),
  '[].connect[].name',
  '[].connect[].urls',
  '[].connect[].username',
  '[].connect[].password_file',
  '[].connect[].token_file',
  '[].connect[].secret_settings',
  '[].connect[].managed',
  '[].connect[].internal_topics.config',
  '[].connect[].internal_topics.offsets',
  '[].connect[].internal_topics.status',
  ...clientTls('[].connect[].tls'),
  '[].metrics.source',
  '[].metrics.port',
  '[].metrics.path',
  '[].metrics.scheme',
  '[].metrics.username',
  '[].metrics.password_file',
  ...clientTls('[].metrics.tls'),
  '[].actions.enabled',
  '[].actions.security',
  '[].actions.produce',
  '[].actions.approval',
  '[].actions.guardrails.max_partitions',
  '[].actions.guardrails.max_replication',
  '[].actions.guardrails.min_throttle_mib',
  '[].actions.guardrails.max_throttle_mib',
  '[].actions.guardrails.max_replay_messages',
  '[].actions.guardrails.strict',
];

/** The families of actions.approval (config.ApprovalFamilies), in the order that the server lists them. */
export const APPROVAL_FAMILIES = ['destructive', 'topics', 'messages', 'offsets', 'placement', 'security', 'ecosystem', 'all'] as const;

/** The defaults of the guardrails when a key is left out (config.Guardrails). */
export const GUARD_DEFAULTS = { max_partitions: 1000, max_replication: 5, min_throttle_mib: 10, max_throttle_mib: 500, max_replay_messages: 100000 };

interface Obj {
  [key: string]: unknown;
}
const obj = (v: unknown): Obj => (typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Obj) : {});
const strings = (v: unknown): string[] => (Array.isArray(v) ? v.map(String) : []);
/** A string, as the server may give a number for an identifier or a name (`id: 1` in YAML): it reads as its text, not as empty. */
const text = (v: unknown) => (typeof v === 'string' ? v : typeof v === 'number' ? String(v) : '');

/** `host:port` (`[::1]:9093` too), the port from 1 to 65535: what a bootstrap address has to be. */
export function brokerProblem(address: string): boolean {
  const m = /^(?:\[[0-9a-fA-F:.]+\]|[^\s:[\]]+):(\d{1,5})$/.exec(address);
  return !m || Number(m[1]) < 1 || Number(m[1]) > 65535;
}

/** The checks that the browser can make alone: an identifier that is empty or taken, a broker with no port, no broker at all. The server says the rest. */
export function validateClusters(value: unknown): Record<string, string> {
  const errors: Record<string, string> = {};
  const seen = new Set<string>();
  (Array.isArray(value) ? value : []).forEach((raw, i) => {
    const c = obj(raw);
    const id = text(c.id);
    if (id === '') errors[`[${i}].id`] = t('settings.form.clusters.err.idRequired');
    else if (seen.has(id)) errors[`[${i}].id`] = t('settings.form.clusters.err.idDup');
    seen.add(id);
    const brokers = strings(c.bootstrap);
    brokers.forEach((b, j) => {
      if (brokerProblem(b)) errors[`[${i}].bootstrap[${j}]`] = t('settings.form.clusters.err.broker');
    });
    // A simulated cluster (sim, which the form keeps without drawing it) has no broker.
    if (brokers.length === 0 && text(c.sim) === '') errors[`[${i}].bootstrap`] = t('settings.form.clusters.err.bootstrapRequired');
  });
  return errors;
}

// ---- What a cluster says of itself ----

export type AuthMode = 'none' | 'basic' | 'bearer';

/** The kind of authentication of a registry or of a Connect cluster, from the keys it holds. */
export function authModeOf(v: unknown): AuthMode {
  const o = obj(v);
  if (text(o.token_file) !== '') return 'bearer';
  if (text(o.username) !== '' || text(o.password_file) !== '') return 'basic';
  return 'none';
}

/** The transport of the connection: `sans TLS`, `TLS` or `mTLS` (a client certificate). */
function wireOf(c: Obj): string {
  const tls = obj(c.tls);
  return tls.enabled !== true ? t('settings.form.clusters.tls.off') : text(tls.cert_file) !== '' || text(tls.keystore_file) !== '' ? 'mTLS' : 'TLS';
}

/** The transport to the brokers, and the SASL mechanism after a plus. */
export function transportOf(c: Obj): string {
  const sasl = text(obj(c.sasl).mechanism);
  return sasl ? `${wireOf(c)} + ${sasl}` : wireOf(c);
}

/** The gestures that a cluster opens to its operators, in a short line; null when it only reads. */
export function opensOf(c: Obj): string | null {
  const a = obj(c.actions);
  if (a.enabled !== true) return null;
  const more = [a.security === true && t('settings.form.clusters.open.security'), a.produce === true && t('settings.form.clusters.open.produce')].filter(Boolean);
  return more.length === 0 ? t('settings.form.clusters.open.write') : t('settings.form.clusters.open.several', { what: [t('settings.form.clusters.open.writeWord'), ...more].join(', ') });
}

const approvalOf = (c: Obj) => strings(obj(c.actions).approval);

/** The family count of the approvals, null when there is none. */
export const approvalLine = (c: Obj): string | null => (approvalOf(c).length > 0 ? tn('settings.form.clusters.approval', approvalOf(c).length) : null);

/** What the guardrails of the cluster do, in one line. */
export function guardLine(c: Obj): string {
  const g = obj(obj(c.actions).guardrails);
  const n = typeof g.max_partitions === 'number' && g.max_partitions > 0 ? g.max_partitions : GUARD_DEFAULTS.max_partitions;
  return t(g.strict === true ? 'settings.form.clusters.guard.strict' : 'settings.form.clusters.guard.warn', { n: num(n) });
}

/** The brokers of the card: the first two, and how many more. */
export function brokersLine(c: Obj): string {
  const list = strings(c.bootstrap);
  if (list.length === 0) return text(c.sim) !== '' ? t('settings.form.clusters.simulated', { preset: text(c.sim) }) : t('settings.form.clusters.noBroker');
  const more = list.length > 2 ? ` · ${t('settings.form.clusters.moreBrokers', { n: list.length - 2 })}` : '';
  return list.slice(0, 2).join(' · ') + more;
}

/** The summary of the group Connexion. */
export function connectionSummary(c: Obj): string {
  const mech = text(obj(c.sasl).mechanism);
  return [tn('settings.form.clusters.brokers', strings(c.bootstrap).length), wireOf(c), mech || t('settings.form.clusters.sasl.none')].join(' · ');
}

const authWord = (v: unknown) => {
  const m = authModeOf(v);
  return m === 'none' ? '' : ` · ${t(m === 'basic' ? 'settings.form.clusters.auth.basicShort' : 'settings.form.clusters.auth.bearerShort')}`;
};

/** The summary of the group Registre de schémas: absent, or what it holds. */
export function registrySummary(c: Obj): string {
  const r = c.schema_registry;
  if (r === undefined) return t('settings.form.clusters.absent');
  return tn('settings.form.clusters.addresses', strings(obj(r).urls).length) + authWord(r);
}

/** The summary of the group Connect. */
export function connectSummary(c: Obj): string {
  const names = (Array.isArray(c.connect) ? c.connect : []).map((x) => text(obj(x).name) || '?');
  return names.length === 0 ? t('settings.form.clusters.absent') : `${tn('settings.form.clusters.connectCount', names.length)} : ${names.join(', ')}`;
}

/** The summary of the group Agents. */
export function agentsSummary(c: Obj): string {
  const m = c.metrics;
  if (m === undefined) return t('settings.form.clusters.absent');
  const o = obj(m);
  return [text(o.source) || '?', o.port !== undefined ? t('settings.form.clusters.port', { n: String(o.port) }) : ''].filter(Boolean).join(', ');
}

/** The summary of the group Gestes. */
export function gesturesSummary(c: Obj): string {
  const a = obj(c.actions);
  const word = (open: boolean, key: 'writes' | 'produce' | 'security') => t(`settings.form.clusters.sum.${key}.${open ? 'open' : 'closed'}`);
  return [word(a.enabled === true, 'writes'), word(a.produce === true, 'produce'), word(a.security === true, 'security')].join(' · ');
}

/** The summary of the group Approbations. */
export function approvalsSummary(c: Obj): string {
  const list = approvalOf(c);
  return list.length === 0 ? t('settings.form.clusters.none') : list.join(', ');
}

/** The summary of the group Garde. */
export function guardSummary(c: Obj): string {
  const g = obj(obj(c.actions).guardrails);
  const n = (k: keyof typeof GUARD_DEFAULTS) => (typeof g[k] === 'number' && (g[k] as number) > 0 ? (g[k] as number) : GUARD_DEFAULTS[k]);
  return [
    t(g.strict === true ? 'settings.form.clusters.sum.strict' : 'settings.form.clusters.sum.warns'),
    t('settings.form.clusters.sum.partitions', { n: num(n('max_partitions')) }),
    t('settings.form.clusters.sum.replication', { n: n('max_replication') }),
    t('settings.form.clusters.sum.throttle', { min: n('min_throttle_mib'), max: n('max_throttle_mib') }),
  ].join(' · ');
}
