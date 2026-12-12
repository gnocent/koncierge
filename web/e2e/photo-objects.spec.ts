import { test, expect } from '@playwright/test';
import { brokerPhoto, curvePhoto, groupPhoto, pngBase64, samePhoto, takenOf, topicPhoto } from '../src/lib/photoObjects';
import type { BrokerDetail, GroupDetail, TopicDetail } from '../src/lib/api';
import { crossingUrl } from './conso-helpers';

// The photo of a group and of a topic (figure 1), outside the browser: the words and the figures are given.
const say = (k: string, v: Record<string, string | number> = {}, n?: number): string => `${k}|${[...Object.values(v), ...(n === undefined ? [] : [n])].join(',')}`;
const fig = (n: number) => `#${n}`;
const pos = (topic: string, partition: number, lag?: number) => ({ topic, partition, lag });
const group = (o: Partial<GroupDetail> = {}, live = true): GroupDetail =>
  ({ at: 777, live, summary: { name: 'billing-sink', lag: 1_284_000 }, group: { name: 'billing-sink', state: 'Stable', members: [{ id: 'm1' }, { id: 'm2' }] }, positions: [pos('orders', 2, 1600), pos('orders', 7, 1_281_400), pos('orders', 1, 0), pos('orders', 3)], ...o }) as unknown as GroupDetail;
const topic = (o: Record<string, number> = {}, live = true): TopicDetail => ({ at: 888, live, summary: { name: 'orders/β', partitions: 12, replication: 3, min_isr: 2, offline: 0, under_replicated: 0, ...o } }) as unknown as TopicDetail;

test.describe('the photo of an object', () => {
  test('a group: state and lag in lines, the partitions most behind as bars (none at zero), the screen as the link', () => {
    const p = groupPhoto(group(), 'banc', say, fig);
    expect(p).toMatchObject({ kind: 'group', clusters: ['banc'], object: 'billing-sink', at: 777, title: 'billing-sink', link: '/c/banc/g/billing-sink?at=777' });
    expect(p.lines).toEqual(['photoObj.group|Stable,photoObj.members|2', 'photoObj.lag|#1284000']);
    expect(p.bars).toEqual([
      { label: 'orders 7', value: 1_281_400, text: '#1281400' },
      { label: 'orders 2', value: 1600, text: '#1600' },
    ]);
  });

  test('at most eight bars, the worst first; no bar when nothing lags; no lag line when it was not read; the link carries the date of the reading, live or past', () => {
    const many = Array.from({ length: 12 }, (_, i) => pos('t', i, i + 1));
    expect(groupPhoto(group({ positions: many }), 'banc', say, fig).bars?.map((b) => b.value)).toEqual([12, 11, 10, 9, 8, 7, 6, 5]);
    const none = groupPhoto(group({ positions: [pos('t', 0, 0)], summary: { name: 'g' } as GroupDetail['summary'] }), 'banc', say, fig);
    expect(none.bars).toBeUndefined();
    expect(none.lines).toHaveLength(1);
    // The sheet says « Voir à cette date » : the link always holds the date (a live screen opened the next day would show another group).
    expect(groupPhoto(group({}, true), 'banc', say, fig).link).toBe('/c/banc/g/billing-sink?at=777');
    expect(groupPhoto(group({}, false), 'banc', say, fig).link).toBe('/c/banc/g/billing-sink?at=777');
    expect(topicPhoto(topic(), 'banc', say).link).toContain('?at=888');
  });

  test('a topic: its shape, and what is not whole only when something is; the name is encoded in the link, never a member or a message', () => {
    const ok = topicPhoto(topic(), 'banc', say);
    expect(ok.lines).toEqual(['photoObj.topic|photoObj.partitions|12,3,2']);
    expect(ok.link).toBe('/c/banc/t/orders%2F%CE%B2?at=888');
    expect(topicPhoto(topic({ under_replicated: 2, offline: 1 }, false), 'banc', say).lines).toEqual(['photoObj.topic|photoObj.partitions|12,3,2', 'photoObj.topicBad|photoObj.underRep|2, photoObj.offline|1']);
    expect(JSON.stringify(groupPhoto(group(), 'banc', say, fig))).not.toContain('m1');
  });
});

test.describe('the words of the photo of an object', () => {
  test('the state is said in the words of the screen, the counts take their plural from the language, a broker out of ISR is not « ok »', () => {
    expect(groupPhoto(group({ group: { name: 'g', state: 'PreparingRebalance', members: [{ id: 'm1' }] } as unknown as GroupDetail['group'] }), 'banc', say, fig, (s) => `<${s}>`).lines[0]).toBe('photoObj.group|<PreparingRebalance>,photoObj.members|1');
    const b = { at: 5, id: 3, host: 'h', port: 9092, replicas: 4, leaders: 1, out_of_isr: 1, fenced: false, lost: false } as unknown as BrokerDetail;
    expect(brokerPhoto(b, 'banc', say, fig).lines).toEqual(['photoObj.broker|h,9092,4,1', 'photoObj.brokerOut|1']);
    expect(brokerPhoto({ ...b, out_of_isr: 0, fenced: true } as BrokerDetail, 'banc', say, fig).lines).toEqual(['photoObj.broker|h,9092,4,1', 'photoObj.brokerFenced|']);
    expect(topicPhoto(topic({ under_replicated: 1 }), 'banc', say).lines[1]).toBe('photoObj.topicBad|photoObj.underRep|1');
  });
});

test.describe('the lag and the bars of a group', () => {
  test('a lag read before the screen is dated by its offsets; a search of the page is said beside the bars', () => {
    const when = (ms: number) => `h${ms}`;
    expect(groupPhoto(group({ offsets_at: 700 }), 'banc', say, fig, undefined, { when }).lines).toEqual(['photoObj.group|Stable,photoObj.members|2', 'photoObj.lagAt|#1284000,h700']);
    expect(groupPhoto(group({ offsets_at: 777 }), 'banc', say, fig, undefined, { when }).lines[1]).toBe('photoObj.lag|#1284000');
    expect(groupPhoto(group(), 'banc', say, fig, undefined, { filter: 'ord' }).lines.at(-1)).toBe('photoObj.filtered|ord');
    expect(groupPhoto(group(), 'banc', say, fig, undefined, { filter: '' }).lines).toHaveLength(2);
  });
});

test.describe('the same photo', () => {
  const take = { title: 'Débit produit', lines: ['x'], image: 'AA==' };
  test('two topics read by the same curve are two photos, and so are a group and a topic of the same name; the title names the object', () => {
    const a = curvePhoto(take, 'banc', 'topic', 'orders', 5000);
    const b = curvePhoto(take, 'banc', 'topic', 'payments', 5000);
    expect(a.title).toBe('orders · Débit produit');
    expect(samePhoto(a, a)).toBe(true);
    expect(samePhoto(a, b)).toBe(false);
    expect(samePhoto(curvePhoto(take, 'banc', 'group', 'orders', 5000), a)).toBe(false);
    expect(samePhoto(a, { ...a, clusters: ['autre'] })).toBe(false);
    expect(samePhoto(a, { ...a, at: 6000 })).toBe(false);
    // The crossing of a group and a topic names both, in the title and in the link.
    const x = curvePhoto({ ...take, title: 'Retard du consumer group sur ce topic' }, 'banc', 'group', 'billing', 5000, 'orders');
    expect(x).toMatchObject({ object: 'billing / orders', title: 'billing / orders · Retard du consumer group sur ce topic', link: crossingUrl('banc', 'billing', 'orders', undefined, { at: '5000' }) });
  });

  test('« a déjà n photos » counts by the object and its cluster, not by a title that other objects share', () => {
    const pieces = [{ object: '3', clusters: ['banc'] }, { object: '3', clusters: ['autre'] }, { object: 'orders', clusters: ['banc'] }, { object: '3', clusters: ['banc'] }];
    expect(takenOf(pieces, 'banc', '3')).toBe(2);
    expect(takenOf(pieces, 'banc', 'Broker 3')).toBe(0);
  });
});

test.describe('the photo of a curve', () => {
  test('the image goes as given, the link is the screen of the object at the marked point; a cluster-wide curve links to the cluster', async () => {
    const take = { title: 'Retard de billing-sink', lines: ['Point de 09:14'], image: 'iVBORw0KGgo=' };
    expect(curvePhoto(take, 'banc', 'group', 'billing-sink', 5000)).toEqual({ kind: 'curve', clusters: ['banc'], object: 'billing-sink', at: 5000, title: 'Retard de billing-sink', lines: ['Point de 09:14'], link: '/c/banc/g/billing-sink?at=5000', image: 'iVBORw0KGgo=' });
    expect(curvePhoto(take, 'banc', 'cluster', 'banc', 5000).link).toBe('/c/banc?at=5000');
    expect(curvePhoto(take, 'banc', 'topic', 'orders/β', 5000).link).toBe('/c/banc/t/orders%2F%CE%B2?at=5000');
  });

  test('a PNG becomes base64 whole, however large', async () => {
    const bytes = new Uint8Array(70_000).map((_, i) => i % 251);
    const b64 = await pngBase64(new Blob([bytes]));
    expect(Buffer.from(b64, 'base64').equals(Buffer.from(bytes))).toBe(true);
  });
});
