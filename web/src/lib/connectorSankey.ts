// v34 C5.11, S-6: the sankey of a connector, as data. A source: the external system, the connector, the topics it writes. A sink: the topics it
// reads, the connector, the external system. Pure: it reads the sheet, asks nothing, and a figure the sheet does not carry stays absent (no zero made
// up). A source rate is an estimate from the series of the topic (it counts what was written, not what the system produced): it is told with "≈".
import type { Connector, ConnectorFlow } from './api';

/** Topics drawn; the others are named in a folded line. */
export const SANKEY_TOPICS_MAX = 12;

export interface ConnectorSankeyTopic {
  name: string;
  /** msg/s: written (source) or read by the group (sink); absent when the collection has no series to say it. */
  rate?: number;
  /** A sink: messages behind, when the group was read. */
  lag?: number;
  /** A sink with a lag is on 'warn'. */
  state: 'ok' | 'warn';
  /** The collection holds no series for the topic: it is drawn dashed and said. */
  measured: boolean;
}

export interface ConnectorSankey {
  type: 'source' | 'sink';
  /** The system on the other side, named by the class of the connector ('' when the class says nothing). */
  external: string;
  connector: { name: string; rate?: number };
  topics: ConnectorSankeyTopic[];
  /** Topics beyond the ones drawn. */
  rest: string[];
  /** The rate of a source is an estimate (≈). */
  approx: boolean;
}

/** "io.confluent.connect.elasticsearch.ElasticsearchSinkConnector" gives "Elasticsearch". */
export function externalName(cls: string): string {
  const last = (cls ?? '').split('.').pop() ?? '';
  return last.replace(/(Sink|Source)?Connector$/, '');
}

const one = (type: 'source' | 'sink', f: ConnectorFlow): ConnectorSankeyTopic => {
  const rate = type === 'sink' ? f.sink?.read_rate : f.rate;
  const lag = type === 'sink' && f.sink?.read ? f.sink.lag : undefined;
  return { name: f.topic, rate, lag, state: lag !== undefined && lag > 0 ? 'warn' : 'ok', measured: f.read };
};

export function connectorSankey(c: Pick<Connector, 'type' | 'name' | 'class' | 'flows'>): ConnectorSankey {
  const all = (c.flows ?? []).map((f) => one(c.type, f));
  // The measured first, the widest first; the topics without series after, by name.
  all.sort((a, b) => Number(b.measured) - Number(a.measured) || (b.rate ?? 0) - (a.rate ?? 0) || a.name.localeCompare(b.name));
  const rated = all.filter((x) => x.rate !== undefined);
  return {
    type: c.type,
    external: externalName(c.class),
    connector: { name: c.name, rate: rated.length ? rated.reduce((n, x) => n + (x.rate ?? 0), 0) : undefined },
    topics: all.slice(0, SANKEY_TOPICS_MAX),
    rest: all.slice(SANKEY_TOPICS_MAX).map((x) => x.name),
    approx: c.type === 'source',
  };
}
