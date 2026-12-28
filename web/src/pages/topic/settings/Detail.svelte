<script lang="ts">
  // The setting chosen, in the right column: its value as said and as written, where it comes from, what it does here, what can be done
  // to it, and the chain that Kafka applies from the override to the default.
  import ConfigOrigin from '../../../components/ConfigOrigin.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { t, tk, tn } from '../../../lib/i18n';
  import { enc } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { TabProps } from '../tabs';
  import type { Setting, SettingsFacts } from './facts';
  import { originSay, settingSay, valueSay } from './say';

  let { s, facts, name, base, keep, past, onchange, onrevert }: Pick<TabProps, 'name' | 'base' | 'keep'> & {
    s: Setting;
    facts: SettingsFacts;
    past: boolean;
    /** Absent when nothing can be changed: there is then no gesture. */
    onchange?: () => void;
    onrevert?: () => void;
  } = $props();

  const words = { t, tn };
  // The explanation of the setting is the bubble of its name, which the shared detail draws.
  const doc = $derived(tk(`configdoc.${s.key}`, {}, ''));
  function explained(node: HTMLElement, text: string) {
    const name = node.querySelector<HTMLElement>('h4 > span')!;
    name.tabIndex = 0;
    return tip(name, text);
  }
  const said = $derived(settingSay(s, facts, words));
  const broker = $derived(s.synonyms?.find((q) => q.source.includes('BROKER')));
  // What the topic inherits once its setting is gone: said only when the server knows it.
  const then = $derived(s.inherited && !s.sensitive ? valueSay(s.inherited, s.key, words) : '');
  const rows = $derived([
    { label: t('tset.table.value'), value: valueSay(s, s.key, words), tone: s.level ?? undefined },
    ...(s.sensitive ? [] : [{ label: t('tset.detail.written'), value: s.value || t('tset.say.empty') }]),
    { label: t('tset.table.from'), value: originSay(s, words) },
    ...(s.default ? [{ label: t('tset.table.default'), value: valueSay(s.default, s.key, words) }] : []),
    ...(broker && !s.sensitive ? [{ label: t('tset.detail.onBrokers'), value: valueSay(broker, s.key, words) }] : []),
  ]);
  // Both open the form, where the change is confirmed.
  const actions = $derived([
    ...(onchange ? [{ text: t('tset.detail.change'), onclick: onchange, testid: `config-pen-${s.key}` }] : []),
    ...(onrevert && s.mine ? [{ text: then ? t('tset.detail.removeThen', { v: then }) : t('tset.detail.remove'), onclick: onrevert, testid: 'config-revert', danger: true }] : []),
  ]);
  const to = (query: Record<string, string>) => keep(`${base}/t/${enc(name)}`, query);
  const links = $derived([
    ...(facts.erase ? [{ href: to({ tab: 'activity' }), more: t('tset.detail.size'), testid: 'config-size-link' }] : []),
    { href: to({ tab: 'config', view: 'batches' }), name: t('tset.detail.batches'), testid: 'config-batches-link' },
  ]);
</script>

<div data-testid="config-detail-{s.key}" use:explained={doc && `${s.key}\n${doc}`}>
  <ObjectDetail icon="configuration" title={s.key} {rows} {links} {actions}>
    {#snippet below()}
      {#if said.says}<p class={s.level ?? ''} data-testid="config-detail-says">{[said.says, said.why].filter(Boolean).join('. ')}.</p>{/if}
    {/snippet}
    {#snippet after()}
      <!-- A past date knows the value only, not where it came from. -->
      {#if !past}<ConfigOrigin entry={s} stale={facts.stale !== null} bare nodoc />{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  p {
    margin: var(--s2) 0;
    font-size: var(--t2);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
