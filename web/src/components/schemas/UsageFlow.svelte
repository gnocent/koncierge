<script lang="ts">
  // The usage of a subject as a flow in three columns: the subject, the topics its name ties it to, the groups that read them.
  // Drawn by MiniFlow from the collection the page already holds; a name leads to its sheet. Beyond a dozen nodes in a column,
  // the next ones are one node "and N others": the detail stays in the view below.
  import MiniFlow, { type MiniLink, type MiniNode } from '../MiniFlow.svelte';
  import type { SchemaUsage } from '../../lib/api';
  import { producedWords, readWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import { estimated } from '../../lib/volume';
  import { addWeights, weightOf, type Weight } from '../../lib/weight';

  let { usage, base }: { usage: SchemaUsage; base: string } = $props();
  const enc = encodeURIComponent;
  const MAX = 12;
  /** Messages per second, and their bytes: a rate that is not measured is no 0, and a sum that lacks one is a floor. */
  interface Flowed { messages: Weight; bytes: Weight }
  const flowed = (rate: number | undefined, mean?: number): Flowed => ({
    messages: { sum: rate ?? 0, known: rate !== undefined, short: rate === undefined },
    bytes: weightOf([{ rate: rate ?? 0, bytes_rate: rate === undefined || mean === undefined ? undefined : rate * mean, rate_partial: rate === undefined }]),
  });
  const together = (a: Flowed, b: Flowed): Flowed => ({ messages: addWeights([a.messages, b.messages]), bytes: addWeights([a.bytes, b.bytes]) });
  const wordsOf = ({ messages: m }: Flowed, say: (n: number) => string) => (!m.known ? t('tabout.draw.rateUnknown') : m.short ? t('tboard.atLeast', { v: say(m.sum) }) : say(m.sum));
  const said = ({ bytes: w }: Flowed) => (w.sum ? estimated(w.sum, w.short) : undefined);
  const readOf = (r: { rate: number; rate_unknown?: boolean }) => (r.rate_unknown ? undefined : r.rate);
  const health = (h?: string) => (h === 'warn' || h === 'bad' ? h : '');

  const flow = $derived.by(() => {
    const topics = usage.topics;
    if (!topics.length) return null;
    const shownTopics = topics.slice(0, MAX);
    const foldedTopics = topics.slice(MAX);
    const topicId = (name: string) => (shownTopics.some((x) => x.name === name) ? `t:${name}` : 'more:t');

    // Each group is one node, whatever the number of topics it reads; the busiest keep their place.
    const byGroup = new Map<string, { flow: Flowed; health?: string }>();
    for (const tp of topics)
      for (const r of tp.readers) {
        const g = byGroup.get(r.group);
        const flow = flowed(readOf(r), tp.mean_size);
        const worse = r.health === 'bad' || (r.health === 'warn' && g?.health !== 'bad');
        byGroup.set(r.group, { flow: g ? together(g.flow, flow) : flow, health: !g || worse ? r.health : g.health });
      }
    const ranked = [...byGroup.entries()].sort((a, b) => b[1].flow.messages.sum - a[1].flow.messages.sum || a[0].localeCompare(b[0]));
    const shownGroups = new Set(ranked.slice(0, MAX).map(([g]) => g));
    const foldedGroups = ranked.slice(MAX);
    const groupId = (g: string) => (shownGroups.has(g) ? `g:${g}` : 'more:g');

    const nodes: MiniNode[] = [{ id: 'subject', col: 0, label: usage.subject, facts: tn('sreg.usage.topics', topics.length), rate: 0 }];
    for (const tp of shownTopics)
      nodes.push({ id: `t:${tp.name}`, col: 1, label: tp.name, facts: tp.never ? t('sreg.usage.never') : wordsOf(flowed(tp.rate), producedWords), also: said(flowed(tp.rate, tp.mean_size)), rate: tp.rate ?? 0, href: `${base}/t/${enc(tp.name)}` });
    if (foldedTopics.length)
      nodes.push({ id: 'more:t', col: 1, label: tn('sujets.usage.more', foldedTopics.length), rate: foldedTopics.reduce((s, x) => s + (x.rate ?? 0), 0) });
    for (const [g, v] of ranked.slice(0, MAX))
      nodes.push({ id: `g:${g}`, col: 2, label: g, facts: wordsOf(v.flow, readWords), also: said(v.flow), rate: v.flow.messages.sum, state: health(v.health), href: `${base}/g/${enc(g)}` });
    if (foldedGroups.length)
      nodes.push({ id: 'more:g', col: 2, label: tn('sujets.usage.more', foldedGroups.length), rate: foldedGroups.reduce((s, [, v]) => s + v.flow.messages.sum, 0) });

    // One ribbon for each pair of nodes: what is folded is summed.
    const pairs = new Map<string, { source: string; target: string; flow: Flowed; gesture: 'produced' | 'read'; state?: string }>();
    const add = (source: string, target: string, flow: Flowed, gesture: 'produced' | 'read', state?: string) => {
      const key = `${source}>${target}`;
      const l = pairs.get(key);
      if (!l) pairs.set(key, { source, target, flow, gesture, state });
      else {
        l.flow = together(l.flow, flow);
        if (state === 'bad' || (state === 'warn' && l.state !== 'bad')) l.state = state;
      }
    };
    for (const tp of topics) {
      add('subject', topicId(tp.name), flowed(tp.rate, tp.mean_size), 'produced');
      for (const r of tp.readers) add(topicId(tp.name), groupId(r.group), flowed(readOf(r), tp.mean_size), 'read', health(r.health));
    }
    const links: MiniLink[] = [...pairs.values()].map(({ flow, ...l }) => ({ ...l, rate: flow.messages.sum, words: wordsOf(flow, l.gesture === 'produced' ? producedWords : readWords), bytes: flow.bytes }));
    return { nodes, links, folded: foldedTopics.length > 0 || foldedGroups.length > 0, readers: byGroup.size };
  });
</script>

<section class="usageflow" data-testid="schema-flux" data-groups={flow?.readers ?? 0}>
  <h3>{t('sujets.usage.title')}</h3>
  {#if !flow}
    <p class="muted" data-testid="schema-flux-none">{usage.no_topic === 'cluster_not_read' ? t('sreg.usage.no.cluster_not_read') : t('sujets.usage.none')}</p>
  {:else}
    <MiniFlow
      titles={[t('sujets.usage.subject'), t('sujets.usage.topics'), t('sujets.usage.groups')]}
      nodes={flow.nodes}
      links={flow.links}
      testid="schema-flux-flow"
      note={t('sujets.usage.note') + (flow.folded ? ' ' + t('sujets.usage.folded', { n: MAX }) : '')}
    />
    {#if !flow.readers}<p class="muted" data-testid="schema-flux-noreader">{t('sujets.usage.noReader')}</p>{/if}
  {/if}
</section>

<style>
  .usageflow {
    margin: var(--s2) 0 var(--s4);
  }
  h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  p {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
</style>
