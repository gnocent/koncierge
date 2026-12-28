// The one way to write the address of an object, under the address of its cluster (`base`). Pure: the unit tests read it.
const enc = encodeURIComponent;

export const topicPath = (base: string, name: string) => `${base}/t/${enc(name)}`;
export const groupPath = (base: string, name: string) => `${base}/g/${enc(name)}`;
export const brokerPath = (base: string, id: string | number) => `${base}/b/${enc(id)}`;
export const machinePath = (base: string, name: string) => `${base}/m/${enc(name)}`;
export const rackPath = (base: string, name: string) => `${base}/rack/${enc(name)}`;
export const connectorPath = (base: string, connect: string, connector: string) => `${base}/connect/${enc(connect)}/${enc(connector)}`;
export const appPath = (base: string, name: string) => `${base}/streams/${enc(name)}`;
export const schemaPath = (base: string, subject: string) => `${base}/schemas?subject=${enc(subject)}`;

/** The screen of an object whose kind comes from the server; none for a kind that has no screen of its own. */
export function objectPath(base: string, kind: string, name: string): string | undefined {
  switch (kind) {
    case 'topic':
      return topicPath(base, name);
    case 'group':
      return groupPath(base, name);
    case 'broker':
      return brokerPath(base, name);
    case 'host':
    case 'machine':
      return machinePath(base, name);
    case 'rack':
      return rackPath(base, name);
    case 'connector': {
      const [connect, ...rest] = name.split('/');
      return connectorPath(base, connect, rest.join('/'));
    }
    case 'application':
    case 'stream':
      return appPath(base, name);
    case 'schema':
    case 'subject':
      return schemaPath(base, name);
  }
  return undefined;
}
