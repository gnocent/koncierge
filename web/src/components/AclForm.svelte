<script lang="ts">
  // New ACLs, from the Security screen or from the access of a topic or a group:
  // an exact ACL (the type of resource, how its name reads, the operations, allow
  // or deny), or the recipe of a producer or a consumer, which writes the ACLs
  // that kafka-acls --producer and --consumer would. The preview lists the exact
  // entries and who gains what; nothing is written before the click.
  import { untrack } from 'svelte';
  import type { ACL, ACLRecipe, ActionBody, ActionResult, ResourceType } from '../lib/api';
  import { t } from '../lib/i18n';
  import { CLUSTER_NAME, OPERATIONS, principalOf, TYPES } from '../lib/security';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';

  type Mode = 'acl' | 'producer' | 'consumer';
  type Pattern = 'literal' | 'prefixed';

  let {
    cluster,
    start,
    onclose,
    ondone,
  }: {
    cluster: string;
    /** What the form starts from: its mode, the topic or the group it was opened on, or the plan of the assistant it is filled with. */
    start: { mode: Mode; topic?: string; group?: string; principal?: string; plan?: ActionBody };
    onclose: () => void;
    ondone?: (result?: ActionResult) => void;
  } = $props();

  // A plan of the assistant fills the form: its recipe, or its ACLs (which share all but the operation).
  const plan = untrack(() => start.plan);
  const recipe = plan?.recipe;
  const first = plan?.acls?.[0];

  let mode = $state<Mode>(untrack(() => recipe?.kind ?? start.mode));
  let principal = $state(untrack(() => recipe?.principal ?? first?.principal ?? start.principal ?? ''));
  let host = $state(recipe?.host ?? first?.host ?? '*');
  // An exact ACL: it starts on the group when opened from one.
  let type = $state<ResourceType>(untrack(() => first?.resource_type ?? (start.group && !start.topic ? 'group' : 'topic')));
  let pattern = $state<Pattern>(first?.pattern ?? 'literal');
  let name = $state(untrack(() => (first ? (first.resource_type === 'cluster' ? '' : first.name) : start.group && !start.topic ? start.group : (start.topic ?? ''))));
  let operations = $state<string[]>(plan?.acls?.map((a) => a.operation) ?? []);
  let permission = $state<'allow' | 'deny'>(first?.permission ?? 'allow');
  // The recipes.
  let topic = $state(untrack(() => recipe?.topic ?? start.topic ?? ''));
  let topicPattern = $state<Pattern>(recipe?.topic_pattern ?? 'literal');
  let group = $state(untrack(() => recipe?.group ?? start.group ?? ''));
  let groupPattern = $state<Pattern>(recipe?.group_pattern ?? 'literal');
  let idempotent = $state(recipe?.idempotent ?? false);
  let txid = $state(recipe?.transactional_id ?? '');
  let txidPattern = $state<Pattern>(recipe?.transactional_id_pattern ?? 'literal');

  const patterns = (): Choice<Pattern>[] => [
    { value: 'literal', text: t('acl.pattern.literal') },
    { value: 'prefixed', text: t('acl.pattern.prefixed') },
  ];
  const modes = $derived<Choice<Mode>[]>([
    { value: 'acl', text: t('acl.mode.acl') },
    { value: 'producer', testid: 'acl-new-producer', text: t('acl.mode.producer') },
    { value: 'consumer', testid: 'acl-new-consumer', text: t('acl.mode.consumer') },
  ]);
  const types = TYPES.map((v): Choice<ResourceType> => ({ value: v, text: v }));
  const ops = $derived<Choice<string>[]>(['All', ...OPERATIONS[type]].map((v) => ({ value: v, text: v })));
  const permissions = $derived<Choice<'allow' | 'deny'>[]>([
    { value: 'allow', text: 'allow' },
    { value: 'deny', text: 'deny' },
  ]);

  function pickType(v: ResourceType) {
    type = v;
    operations = operations.filter((o) => o === 'All' || OPERATIONS[v].includes(o));
  }
  // All covers the others: taking it drops them, taking another drops it.
  function toggle(op: string) {
    if (operations.includes(op)) operations = operations.filter((o) => o !== op);
    else operations = op === 'All' ? ['All'] : [...operations.filter((o) => o !== 'All'), op];
  }

  const request = $derived.by((): ActionBody | null => {
    const who = principalOf(principal);
    const from = host.trim() || '*';
    if (!who) return null;
    if (mode === 'acl') {
      const n = type === 'cluster' ? CLUSTER_NAME : name.trim();
      if (!n || !operations.length) return null;
      const acls: ACL[] = ['All', ...OPERATIONS[type]]
        .filter((o) => operations.includes(o))
        .map((operation) => ({ resource_type: type, pattern: type === 'cluster' ? 'literal' : pattern, name: n, principal: who, host: from, operation, permission }));
      return { kind: 'acl.create', acls };
    }
    if (!topic.trim() || (mode === 'consumer' && !group.trim())) return null;
    const recipe: ACLRecipe = { kind: mode, principal: who, host: from, topic: topic.trim(), topic_pattern: topicPattern };
    if (mode === 'consumer') Object.assign(recipe, { group: group.trim(), group_pattern: groupPattern });
    else {
      if (idempotent) recipe.idempotent = true;
      if (txid.trim()) Object.assign(recipe, { transactional_id: txid.trim(), transactional_id_pattern: txidPattern });
    }
    return { kind: 'acl.create', recipe };
  });
</script>

<ActionPanel
  {cluster}
  title={t(`acl.title.${mode}` as 'acl.title.acl')}
  help={t(`acl.help.${mode}` as 'acl.help.acl')}
  {request}
  label={t('acl.confirm')}
  previewFirst={!!plan}
  {onclose}
  {ondone}
>
  <Blocks label={t('acl.mode')} choices={modes} value={mode} onchange={(v) => (mode = v)} name="acl-mode" />
  <label class="grow">{t('acl.principal')}<input type="text" autocomplete="off" spellcheck="false" placeholder="User:alice" bind:value={principal} data-testid="acl-who" /></label>
  <label>{t('acl.host')}<input type="text" autocomplete="off" spellcheck="false" bind:value={host} data-testid="acl-host" /></label>

  {#if mode === 'acl'}
    <Blocks label={t('acl.type')} choices={types} value={type} onchange={pickType} name="acl-type" />
    {#if type !== 'cluster'}
      <Blocks label={t('acl.pattern')} choices={patterns()} value={pattern} onchange={(v) => (pattern = v)} name="acl-pattern" />
      <label class="grow">{t('acl.name')}<input type="text" autocomplete="off" spellcheck="false" bind:value={name} data-testid="acl-name" /></label>
    {/if}
    <Blocks label={t('acl.operations')} choices={ops} values={operations} ontoggle={toggle} name="acl-operations" />
    <Blocks label={t('acl.permission')} choices={permissions} value={permission} onchange={(v) => (permission = v)} name="acl-permission" />
  {:else}
    <label class="grow">{t('acl.topic')}<input type="text" autocomplete="off" spellcheck="false" bind:value={topic} data-testid="acl-topic" /></label>
    <Blocks label={t('acl.topicPattern')} choices={patterns()} value={topicPattern} onchange={(v) => (topicPattern = v)} name="acl-topic-pattern" />
    {#if mode === 'consumer'}
      <label class="grow">{t('acl.group')}<input type="text" autocomplete="off" spellcheck="false" bind:value={group} data-testid="acl-group" /></label>
      <Blocks label={t('acl.groupPattern')} choices={patterns()} value={groupPattern} onchange={(v) => (groupPattern = v)} name="acl-group-pattern" />
    {:else}
      <label class="check"><input type="checkbox" bind:checked={idempotent} data-testid="acl-idempotent" /> {t('acl.idempotent')}</label>
      <label class="grow">{t('acl.txid')}<input type="text" autocomplete="off" spellcheck="false" bind:value={txid} data-testid="acl-txid" /></label>
      {#if txid.trim()}
        <Blocks label={t('acl.txidPattern')} choices={patterns()} value={txidPattern} onchange={(v) => (txidPattern = v)} name="acl-txid-pattern" />
      {/if}
    {/if}
  {/if}
</ActionPanel>
