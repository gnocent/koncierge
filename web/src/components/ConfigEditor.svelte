<script lang="ts">
  // The settings of a topic: those a line of the list hands over, or any other.
  // Removing one sends it back to its default.
  import { untrack } from 'svelte';
  import { api, type ActionBody, type ConfigEntry } from '../lib/api';
  import { t, tk } from '../lib/i18n';
  import { rawText, readableText } from '../lib/configReadable';
  import ActionPanel from './ActionPanel.svelte';
  import Icon from './Icon.svelte';

  let {
    cluster,
    topic,
    blocked = '',
    seed,
    bare = false,
    onclose,
  }: {
    cluster: string;
    topic: string;
    /** Why nothing can be changed now (the cluster does not answer); empty when it can. */
    blocked?: string;
    /** The settings of a plan of the assistant (a value to set, null to take the override off): the form opens on them, its preview comes at once. */
    seed?: Record<string, string | null>;
    /** The page holds « Modifier » in its bar: no button here. */
    bare?: boolean;
    /** The form was applied or cancelled: what had opened it is spent. */
    onclose?: () => void;
  } = $props();

  interface Row {
    key: string;
    value: string;
    remove: boolean;
  }

  let rows = $state<Row[]>([]);
  let known = $state.raw<ConfigEntry[]>([]);
  const open = $derived(rows.length > 0);
  // The form was opened by a plan: its preview comes once, nothing is written before the click.
  let seeded = $state(false);
  let applied: typeof seed;
  $effect(() => {
    if (!seed || blocked || applied === seed) return;
    applied = seed;
    untrack(() => {
      rows = Object.entries(seed).map(([key, v]) => ({ key, value: v ?? '', remove: v === null }));
      seeded = rows.length > 0;
    });
  });

  $effect(() => {
    if (!open) return;
    const ctrl = new AbortController();
    api
      .topicConfig(cluster, topic, ctrl.signal)
      .then((r) => (known = r.items))
      .catch(() => {});
    return () => ctrl.abort();
  });

  /** Puts a setting in the form. */
  export function edit(e?: ConfigEntry) {
    if (!e) rows.push({ key: '', value: '', remove: false });
    else if (!rows.some((r) => r.key === e.key)) rows.push({ key: e.key, value: e.sensitive ? '' : e.value, remove: false });
  }

  /** Opens the form on an empty line; one already open stays as it is. */
  export function begin() {
    if (!open) edit();
  }

  // A known key starts from the value it has.
  function chosen(r: Row) {
    const e = known.find((k) => k.key === r.key);
    if (e && !r.value && !e.sensitive) r.value = e.value;
  }

  const entryOf = (key: string) => known.find((k) => k.key === key.trim());
  /** What the value typed reads as, and what it replaces. */
  function typed(r: Row) {
    const e = entryOf(r.key);
    const now = e && !e.sensitive ? readableText(e.readable, e.key) : '';
    const next = rawText(r.key.trim(), r.value, e?.type);
    return next ? { next, now: now && now !== next ? now : '' } : null;
  }
  /** What the key becomes once its override is removed: the next link of the chain that Kafka gave. */
  function back(r: Row) {
    const e = entryOf(r.key);
    if (!e?.inherited) return e ? { text: '', name: '', raw: '', source: '' } : null;
    const i = e.inherited;
    return { text: readableText(i.readable, i.name) || i.value, name: i.name, raw: i.value, source: tk(`config.source.${i.source}`, {}, i.source) };
  }

  const request = $derived.by((): ActionBody | null => {
    const config: Record<string, string | null> = {};
    for (const r of rows) {
      if (r.key.trim()) config[r.key.trim()] = r.remove ? null : r.value;
    }
    return Object.keys(config).length ? { kind: 'topic.config', topic, config } : null;
  });
</script>

{#if open}
  <ActionPanel {cluster} title={t('action.title.config', { topic })} {request} label={t('action.confirm.config')} previewFirst={seeded} onclose={() => ((rows = []), (seeded = false), onclose?.())}>
    {#each rows as r, i (i)}
      <div class="line">
        <label class="grow">{t('action.config.key')}<input type="text" list="config-keys" autocomplete="off" spellcheck="false" bind:value={r.key} onchange={() => chosen(r)} data-testid={`config-key-${i}`} /></label>
        <label class="grow">{t('action.config.value')}<input type="text" autocomplete="off" spellcheck="false" bind:value={r.value} disabled={r.remove} data-testid={`config-value-${i}`} />
          {#if !r.remove && typed(r)}
            {@const v = typed(r)!}
            <span class="under" data-testid={`config-typed-${i}`}>= <b>{v.next}</b>{#if v.now}{' '}{t('action.config.insteadOf', { now: v.now })}{/if}</span>
          {/if}
        </label>
        <label class="check"><input type="checkbox" bind:checked={r.remove} data-testid={`config-remove-${i}`} /> {t('action.config.remove')}</label>
        <button type="button" class="drop" aria-label={t('action.config.drop')} onclick={() => rows.splice(i, 1)}>×</button>
        {#if r.remove && back(r)}
          {@const b = back(r)!}
          <span class="under back" data-testid={`config-back-${i}`}>
            {#if b.name}{t('action.config.becomes')} <b>{b.text}</b> (<span class="mono">{b.name} = {b.raw}</span>, {b.source}){:else}{t('action.config.becomesUnknown')}{/if}
          </span>
        {/if}
      </div>
    {/each}
    <datalist id="config-keys">
      {#each known as e (e.key)}<option value={e.key}></option>{/each}
    </datalist>
    <button type="button" onclick={() => edit()} data-testid="config-add">{t('action.config.add')}</button>
  </ActionPanel>
{:else if !bare}
  <button class="act" onclick={() => edit()} disabled={!!blocked} data-testid="config-edit"><Icon name="pencil" size={14} /> {t('action.config.edit')}</button>
  {#if blocked}<span class="muted blocked" data-testid="config-blocked">{blocked}</span>{/if}
{/if}

<style>
  .line {
    display: flex;
    flex: 1 1 100%;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s2);
  }
  .drop {
    padding: 0 var(--s2);
  }
  .act {
    margin-bottom: var(--s2);
  }
  .blocked {
    margin-left: var(--s2);
    font-size: var(--t1);
  }
  .under {
    display: block;
    margin-top: var(--s1);
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  .under b {
    color: var(--text);
  }
  .back {
    flex: 1 1 100%;
  }
  .mono {
    font-family: var(--mono);
  }
</style>
