// A mail relay for a demo or a test server: takes every mail, delivers none, and refuses a recipient whose address holds "refus".
// Usage: node scripts/demo-smtp.mjs [port]
import { createServer } from 'node:net';

const port = Number(process.argv[2] ?? 2580);
createServer((c) => {
  let data = false;
  let rest = '';
  const say = (line) => c.write(`${line}\r\n`);
  c.on('error', () => {});
  say('220 relay.example.org ready');
  c.on('data', (chunk) => {
    const lines = (rest + chunk).split('\r\n');
    rest = lines.pop();
    for (const line of lines) {
      if (data) {
        if (line === '.') { data = false; say('250 taken'); }
        continue;
      }
      const verb = line.slice(0, 4).toUpperCase();
      if (verb === 'DATA') { data = true; say('354 go on'); }
      else if (verb === 'QUIT') { say('221 bye'); c.end(); }
      else if (verb === 'RCPT' && /refus/i.test(line)) say('550 5.1.1 no such mailbox');
      else say('250 ok');
    }
  });
}).listen(port, '127.0.0.1', () => console.log(`demo relay on 127.0.0.1:${port}`));
