<script lang="ts">
  // What a figure of the top line opens: the sizes of the messages judged, their schemas, or the rules that mask. A click on a size or on a
  // schema sets the condition; « Lire » reads it.
  import { PANEL, onEscape } from '../../../lib/keys';
  import SchemaCounts from '../../../components/messages/SchemaCounts.svelte';
  import FormFieldsList from '../../../components/messages/FormFieldsList.svelte';
  import SizeHistogram from '../../../components/messages/SizeHistogram.svelte';
  import type { Message, MessagePage } from '../../../lib/api/messages';
  import { bytes } from '../../../lib/format';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { fromParams, LIMITS, newBlock, toParams, type Block } from '../../../lib/messages/where';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { isUnreadable, type Facts } from './facts';
  import { retypedSaid } from './top';

  let { id, cluster, name, page, facts, onclose }: { id: 'size' | 'shapes' | 'masked'; cluster: string; name: string; page: MessagePage; facts: Facts; onclose: () => void } = $props();

  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const items = $derived<Message[]>(page.items ?? []);
  const blocks = $derived(fromParams(Object.fromEntries(['key', 'value', 'header', 'field', 'decoded', 'where'].map((k) => [k, router.query.get(k) ?? ''])) as unknown as Parameters<typeof fromParams>[0]));
  const full = $derived(blocks.and.length >= LIMITS.and);
  function add(b: Block) {
    const params = toParams({ and: [...blocks.and, b], or: blocks.or });
    router.set({ ...Object.fromEntries(Object.entries(params).map(([k, v]) => [k, v || null])), cursor: null, wait: 1 }, false);
    onclose();
  }
  $effect(() =>
    onEscape(PANEL, () => {
      onclose();
      return true;
    }),
  );

</script>

<div class="panel" data-testid={`messages-figure-${id}`}>
  <button type="button" class="btn close" onclick={onclose}>{t('msgcmp.close')}</button>
  {#if id === 'size'}
    {#if page.stats?.sizes.count}
      <SizeHistogram sizes={page.stats.sizes} onpick={(edge) => add({ ...newBlock('message'), op: 'size_ge', value: String(edge / 1024), unit: 'KiB' })} {full} />
    {:else if facts.size}
      <p>{t('mread.fig.median', { most: bytes(facts.size.most) })}&nbsp;: <b>{bytes(facts.size.median)}</b></p>
    {/if}
  {:else if id === 'shapes'}
    {#if page.stats}<SchemaCounts stats={page.stats} {items} onpick={(s) => add({ ...newBlock('message'), op: 'schema_id', value: String(s) })} {full} />{/if}
    <FormFieldsList {items} structure={page.structure} unreadable={isUnreadable} />
    {#each facts.lacks as l (l.shape)}<p>{t('mread.top.without', { n: l.messages, field: l.fields.join(', '), parts: l.partitions.map((p) => `p${p}`).join(', ') })}</p>{/each}
    {#each facts.retyped as r (r.field)}<p data-testid="messages-retyped">{retypedSaid(r, words)}</p>{/each}
  {:else}
    <ul>
      {#each facts.masked as m (m.field)}<li><b>{m.field}</b> <span class="muted">{m.rule}</span></li>{/each}
    </ul>
    <a href={href(`/c/${enc(cluster)}/t/${enc(name)}`, { tab: 'config', view: 'masking' })} data-testid="masking-see-rules">{t('masking.seeRules')}</a>
  {/if}
</div>

<style>
  .panel {
    position: relative;
    max-height: 18rem;
    overflow: auto;
    padding: var(--s3);
    border: 1px solid var(--accent);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .close {
    float: right;
    margin-left: var(--s3);
  }
  p {
    margin: 0;
  }
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
</style>
