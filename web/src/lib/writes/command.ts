// The command of an advice of the axis Write that changes a setting of Kafka: kafka-configs.sh, the address of the cluster left to fill in.
// A broker setting is changed on one broker; `num.replica.fetchers` has no broker to name and is set for all (`--entity-default`).
import type { WriteAdvice, WriteAdviceCode } from '../api/writes';

const KEYS: Partial<Record<WriteAdviceCode, string>> = { fetchers: 'num.replica.fetchers', handlers: 'num.io.threads', networks: 'num.network.threads' };
/** What a setting or its value may be made of: the command is meant to be pasted in a shell. */
const SAFE = /^[A-Za-z0-9._-]+$/;

/** The command to copy, or null when the advice changes no setting (or when the server did not say which). */
export function adviceCommand(a: WriteAdvice): string | null {
  const key = a.key ?? KEYS[a.code];
  if (!KEYS[a.code] || !key || a.value === undefined || !SAFE.test(key) || !SAFE.test(String(a.value))) return null;
  const all = a.code === 'fetchers';
  if (!all && (a.broker === undefined || !Number.isInteger(a.broker) || a.broker < 0)) return null;
  return [
    'kafka-configs.sh --bootstrap-server … \\',
    '  --command-config admin.properties \\',
    `  --entity-type brokers ${all ? '--entity-default' : `--entity-name ${a.broker}`} --alter \\`,
    `  --add-config ${key}=${a.value}`,
  ].join('\n');
}
