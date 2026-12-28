// The addresses of the former list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { translate } = await import('../src/pages/groups/address.ts');

const read = (query: string) => translate(new URLSearchParams(query));

test('an address of the screen stays as it is', () => {
  for (const q of ['', 'tab=groups', 'tab=groups&by=host&lu=host:h', 'tab=groups&as=table&sort=lag&dir=desc', 'tab=groups&by=size&q=x&win=7d&at=1']) assert.equal(read(q), null, q);
});

test('the former views lead to the axis or the view that says them', () => {
  assert.deepEqual(read('tab=groups&by=read'), { by: null });
  assert.deepEqual(read('tab=groups&by=lag'), { by: null });
  assert.deepEqual(read('tab=groups&as=time&unit=bytes&at=5'), { as: null });
  assert.deepEqual(read('tab=groups&as=topology&at=5'), { as: null, by: 'host' });
  assert.deepEqual(read('tab=groups&as=topology&side=brokers&pick=3&color=rack&tsort=x&group_by=net'), { as: null, by: 'broker', lu: 'broker:3', side: null, pick: null, color: null, tsort: null, group_by: null });
  assert.deepEqual(read('tab=groups&as=topology&pick=10.0.0.1'), { as: null, by: 'host', lu: 'host:10.0.0.1', pick: null });
});

test('a sort without a view opens the table', () => {
  assert.deepEqual(read('tab=groups&sort=priority'), { as: 'table' });
  assert.deepEqual(read('tab=groups&as=topology&sort=lag'), { as: 'table' });
});
