<script lang="ts">
  // The object that reduces the screen, beside its title: its drawing, the words, its name, and the cross that takes it off.
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import type { Critere } from '../../lib/criteres';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';

  let { critere }: { critere: Critere } = $props();
  const PICTO: Record<Critere['kind'], string> = { broker: 'broker', machine: 'machine', rack: 'rack', net: 'network', topic: 'messages', family: 'folder', group: 'people', team: 'people', tag: 'tag', connector: 'connector', cluster: 'cluster', subject: 'messages' };
  const words = $derived(critere.key ? t(`critere.${critere.key}` as Key) : '');
  const more = $derived(critere.more ? t(`critere.more.${critere.more}`) : '');
  const said = $derived([words, critere.name, more].filter(Boolean).join(' '));
  const bubble = $derived(critere.brokers ? `${said} (${t('critere.brokers', { list: critere.brokers })})` : said);
  const off = () => router.set(Object.fromEntries([...critere.params, 'offset'].map((p) => [p, null])), false);
</script>

<span class="critere" data-testid="critere" data-param={critere.params[0]} title={bubble}>
  <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true"><DrawPicto name={PICTO[critere.kind] as never} x={0} y={0} size={18} /></svg>
  <span class="words">{words} {#if critere.name}<b>{critere.name}</b>{/if} {more}</span>
  <button type="button" onclick={off} aria-label={t('filter.remove', { name: said })} data-testid="critere-off-{critere.params[0]}">×</button>
</span>

<style>
  .critere {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    max-width: min(30rem, 100%);
    height: 32px;
    padding: 0 var(--s1) 0 var(--s2);
    border: 1.5px solid var(--accent);
    border-radius: 999px;
    background: var(--accent-soft);
    font-size: var(--t3);
    white-space: nowrap;
  }
  .words {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  svg {
    flex: none;
  }
  button {
    display: grid;
    place-items: center;
    flex: none;
    width: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: transparent;
    box-shadow: none;
    color: var(--accent);
    font-size: var(--t4);
    line-height: 1;
  }
  button:hover {
    background: var(--accent);
    color: var(--surface);
  }
</style>
