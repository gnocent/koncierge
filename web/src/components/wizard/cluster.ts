// The cluster the assistant "Add a cluster" builds, in the JSON keys of the configuration, for the checks of its steps.

export type SecurityMode = 'none' | 'tls' | 'mtls' | 'sasl';

export interface SecurityForm {
  mode: SecurityMode;
  ca: string;
  cert: string;
  key: string;
  mechanism: 'SCRAM-SHA-512' | 'SCRAM-SHA-256' | 'PLAIN';
  user: string;
  passwordFile: string;
  saslTls: boolean;
  /** What the link of the tool can also carry: Java stores and their password files, the host name check. */
  truststore: string;
  truststorePasswordFile: string;
  keystore: string;
  keystorePasswordFile: string;
  skipHostnameVerify: boolean;
  /** The password of whoever adds the cluster: kept in memory, sent with the checks, never stored. */
  password: string;
}

/** The agents chosen have no port that they can be read at: the step is not over (a simulated cluster has none). */
export const portMissing = (m: MetricsForm): boolean => m.source !== 'none' && !m.sim && portOf(m.port) === null;

/** A port as it may go in a line to copy: a whole number from 1 to 65535, else null. */
export function portOf(v: unknown): number | null {
  const port = typeof v === 'number' || typeof v === 'string' ? Number(v) : 0;
  return Number.isInteger(port) && port > 0 && port <= 65535 ? port : null;
}

export const newSecurityForm = (): SecurityForm => ({ mode: 'none', ca: '', cert: '', key: '', mechanism: 'SCRAM-SHA-512', user: '', passwordFile: '', saslTls: true, truststore: '', truststorePasswordFile: '', keystore: '', keystorePasswordFile: '', skipHostnameVerify: false, password: '' });

/** The state of the tile `messages`. */
export type MessagesState = 'ok' | 'missing' | 'partial' | 'none' | 'unknown';

/** The key of the sentence that closes the rights when the six first are proved, after the optional seventh. Without a state (an older server): all read. */
export function rightsVerdict(messages: MessagesState | null | undefined): 'wizard.rights.allOk' | 'wizard.rights.exceptMessages' | 'wizard.rights.exceptSome' | 'wizard.rights.messagesNotTried' {
  switch (messages) {
    case 'missing': return 'wizard.rights.exceptMessages';
    case 'partial': return 'wizard.rights.exceptSome';
    case 'none':
    case 'unknown': return 'wizard.rights.messagesNotTried';
    default: return 'wizard.rights.allOk';
  }
}

/** What the steps proved, for the summary of the last one; null while a step has not said (or its answer went stale). */
export interface Outcomes {
  rightsMissing: number | null;
  rightsUnproved: number | null;
  /** The seventh tile, the messages (optional); null while the step has not said. */
  messages: MessagesState | null;
  metricsRead: { n: number; total: number } | null;
  /** The brokers joined at the last security test, out of those announced. */
  brokers: { n: number; total: number } | null;
}

/** The files of secrets that the forms name (the others, CA, certificate and truststore, are public: publicFiles, internal/config/settings_weaker.go). The metrics count when asked for and on. */
export function secretFiles(s: SecurityForm, m?: MetricsForm): string[] {
  const files =
    s.mode === 'sasl'
      ? [s.passwordFile, ...(s.saslTls ? [s.truststorePasswordFile] : [])]
      : s.mode === 'none'
        ? []
        : [s.truststorePasswordFile, ...(s.mode === 'mtls' ? [s.key, s.keystore, s.keystorePasswordFile] : [])];
  if (m && m.source !== 'none') {
    files.push(m.passwordFile);
    for (const [k, v] of Object.entries(m.tls ?? {})) if (k.endsWith('_file') && !['ca_file', 'cert_file', 'truststore_file'].includes(k) && typeof v === 'string') files.push(v);
  }
  return files.map((f) => f.trim()).filter((f) => f !== '');
}

/** A file of secrets is named: the server reads it, so the checks ask for the password of the person. */
export const namesSecretFile = (s: SecurityForm, m?: MetricsForm): boolean => secretFiles(s, m).length > 0;

/** The agent of metrics of the brokers (JMX): none, a jmx_exporter page (prometheus) or a Jolokia agent. */
export interface MetricsForm {
  source: 'none' | 'prometheus' | 'jolokia';
  port: string;
  /** What the link of the tool can also carry: the agent of a broker by its address, the page, https, basic authentication, TLS of the agent, the simulated agents. */
  brokers: Record<string, string>;
  path: string;
  scheme: string;
  username: string;
  passwordFile: string;
  tls: Record<string, unknown> | null;
  sim: boolean;
}
export const newMetricsForm = (): MetricsForm => ({ source: 'none', port: '', brokers: {}, path: '', scheme: '', username: '', passwordFile: '', tls: null, sim: false });

/** The id the server draws from a name (internal/api/clusters_add.go clusterID): accents dropped, lowercase letters and digits, dashes between. */
export const idOf = (name: string): string => name.normalize('NFD').replace(/\p{Mn}/gu, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');

export function clusterBody(addresses: string[], s: SecurityForm, more: { name?: string; metrics?: MetricsForm; environment?: string; principal?: string; sim?: string } = {}): Record<string, unknown> {
  const c: Record<string, unknown> = {};
  if (more.name?.trim()) c.name = more.name.trim();
  if (more.environment) c.environment = more.environment;
  if (more.sim) c.sim = more.sim;
  if (addresses.length || !more.sim) c.bootstrap = addresses;
  if (more.principal?.trim()) c.principal = more.principal.trim();
  const m = more.metrics;
  const port = portOf(m?.port);
  if (m && m.source !== 'none' && (port !== null || m.sim)) {
    const o: Record<string, unknown> = { source: m.source };
    if (port !== null) o.port = port;
    if (Object.keys(m.brokers).length) o.brokers = m.brokers;
    if (m.path) o.path = m.path;
    if (m.scheme) o.scheme = m.scheme;
    if (m.username) o.username = m.username;
    if (m.passwordFile) o.password_file = m.passwordFile;
    if (m.tls) o.tls = m.tls;
    if (m.sim) o.sim = true;
    c.metrics = o;
  }
  const file = (k: string, v: string) => (v.trim() ? { [k]: v.trim() } : {});
  if (s.mode === 'tls' || s.mode === 'mtls' || (s.mode === 'sasl' && s.saslTls)) {
    const client = s.mode === 'mtls' ? { ...file('cert_file', s.cert), ...file('key_file', s.key), ...file('keystore_file', s.keystore), ...file('keystore_password_file', s.keystorePasswordFile) } : {};
    c.tls = {
      enabled: true,
      ...file('ca_file', s.ca),
      ...file('truststore_file', s.truststore),
      ...file('truststore_password_file', s.truststorePasswordFile),
      ...client,
      ...(s.skipHostnameVerify ? { skip_hostname_verify: true } : {}),
    };
  }
  if (s.mode === 'sasl') c.sasl = { mechanism: s.mechanism, username: s.user.trim(), ...file('password_file', s.passwordFile) };
  return c;
}

export interface Prefill {
  addresses: string[];
  security: SecurityForm;
  metrics: MetricsForm;
  name: string;
  environment: string;
  principal: string;
  sim: string;
  /** The keys of the link that the assistant does not take over: shown on screen, never lost in silence. */
  ignored: string[];
}

const KNOWN = {
  '': ['bootstrap', 'name', 'environment', 'principal', 'sim', 'tls', 'sasl', 'metrics'],
  tls: ['enabled', 'ca_file', 'cert_file', 'key_file', 'truststore_file', 'truststore_password_file', 'keystore_file', 'keystore_password_file', 'skip_hostname_verify'],
  sasl: ['mechanism', 'username', 'password_file'],
  metrics: ['source', 'port', 'brokers', 'path', 'scheme', 'username', 'password_file', 'tls', 'sim'],
};
const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): string => (typeof v === 'string' ? v : '');

/** The forms filled from a cluster in the JSON keys of the configuration (the link of the tool add_cluster: `#c=<base64url>`). Null when it is not one. */
export function fromCluster(raw: string): Prefill | null {
  try {
    const b64 = raw.replace(/^#?c=/, '').replace(/-/g, '+').replace(/_/g, '/');
    const c = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(b64), (ch) => ch.charCodeAt(0))));
    if (!isObj(c) || !(Array.isArray(c.bootstrap) || (typeof c.sim === 'string' && c.sim !== ''))) return null;
    const ignored: string[] = [];
    for (const k of Object.keys(c)) if (!KNOWN[''].includes(k)) ignored.push(k);
    for (const sec of ['tls', 'sasl', 'metrics'] as const) if (isObj(c[sec])) for (const k of Object.keys(c[sec])) if (!KNOWN[sec].includes(k)) ignored.push(`${sec}.${k}`);
    const tls = isObj(c.tls) ? c.tls : {};
    const s = newSecurityForm();
    Object.assign(s, {
      ca: str(tls.ca_file), cert: str(tls.cert_file), key: str(tls.key_file),
      truststore: str(tls.truststore_file), truststorePasswordFile: str(tls.truststore_password_file),
      keystore: str(tls.keystore_file), keystorePasswordFile: str(tls.keystore_password_file),
      skipHostnameVerify: tls.skip_hostname_verify === true,
    });
    const client = s.cert || s.key || s.keystore || s.keystorePasswordFile;
    if (isObj(c.sasl) && c.sasl.mechanism) {
      Object.assign(s, { mode: 'sasl', mechanism: str(c.sasl.mechanism).toUpperCase(), user: str(c.sasl.username), passwordFile: str(c.sasl.password_file), saslTls: tls.enabled === true });
      if (client) ignored.push(...['cert_file', 'key_file', 'keystore_file', 'keystore_password_file'].filter((k) => tls[k]).map((k) => `tls.${k}`));
    } else if (tls.enabled === true) s.mode = client ? 'mtls' : 'tls';
    else if (Object.keys(tls).some((k) => k !== 'enabled')) ignored.push('tls');
    const m = newMetricsForm();
    const mc = isObj(c.metrics) ? c.metrics : null;
    const portRead = portOf(mc?.port) !== null;
    if (mc && (mc.source === 'prometheus' || mc.source === 'jolokia')) {
      Object.assign(m, {
        source: mc.source, port: String(portOf(mc.port) ?? ''),
        brokers: isObj(mc.brokers) ? Object.fromEntries(Object.entries(mc.brokers).map(([k, v]) => [k, String(v)])) : {},
        path: str(mc.path), scheme: str(mc.scheme), username: str(mc.username), passwordFile: str(mc.password_file),
        tls: isObj(mc.tls) ? mc.tls : null, sim: mc.sim === true,
      });
      if (mc.port && !portRead) ignored.push('metrics.port');
    } else if (mc) ignored.push('metrics');
    return {
      addresses: Array.isArray(c.bootstrap) ? c.bootstrap.map(String) : [],
      security: s, metrics: m, name: str(c.name), environment: str(c.environment), principal: str(c.principal), sim: str(c.sim), ignored,
    };
  } catch {
    return null;
  }
}
