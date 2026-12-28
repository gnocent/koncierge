<script lang="ts">
  // A quota: the limits of a user, a client, an address, or a user and a client
  // together, each with a name or the default of its type. The limits are
  // notches, with an exact entry behind them; the preview shows each value before
  // and after. Removing a quota is a plan of its own, on the same entity.
  import { untrack } from 'svelte';
  import type { ActionBody, Quota, QuotaEntity } from '../lib/api';
  import { byteUnit, bytes, num } from '../lib/format';
  import { limitBytes, limitSent, limitShown } from '../lib/formKeeps';
  import { t, type Key } from '../lib/i18n';
  import { entityWords, quotaKeys, type QuotaKind } from '../lib/security';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import StepSlider from './StepSlider.svelte';

  // The notches of each limit, in the unit it is said in: MiB/s for the bytes.
  const NOTCHES: Record<string, number[]> = {
    producer_byte_rate: [1, 2, 5, 10, 25, 50, 100, 200, 500, 1000],
    consumer_byte_rate: [1, 2, 5, 10, 25, 50, 100, 200, 500, 1000],
    request_percentage: [5, 10, 25, 50, 100, 200, 400],
    controller_mutation_rate: [1, 5, 10, 25, 50, 100, 500],
    connection_creation_rate: [1, 5, 10, 25, 50, 100, 500, 1000],
  };
  const inBytes = (k: string) => k.endsWith('_byte_rate');
  const unit = (k: string) => (inBytes(k) ? `${byteUnit(2)}/s` : k === 'request_percentage' ? '%' : '/s');
  function said(k: string, v: number): string {
    const small = limitBytes(k, v, quota?.values[k as keyof Quota['values']]);
    return small === null ? `${num(v)} ${unit(k)}` : `${bytes(small)}/s`;
  }

  let {
    cluster,
    quota,
    remove = false,
    onclose,
  }: {
    cluster: string;
    /** The quota to change or to remove; to set a new one, none. */
    quota?: Quota;
    remove?: boolean;
    onclose: () => void;
  } = $props();

  const kindOf = (q?: Quota): QuotaKind => (!q ? 'user' : q.entity.length === 2 ? 'user+client-id' : (q.entity[0].type as QuotaKind));
  let kind = $state<QuotaKind>(untrack(() => kindOf(quota)));
  // A name per part of the entity; a part with no name is the default of its type.
  let names = $state<Record<string, string>>(untrack(() => Object.fromEntries((quota?.entity ?? []).map((e) => [e.type, e.name]))));
  let defaults = $state<Record<string, boolean>>(untrack(() => Object.fromEntries((quota?.entity ?? []).map((e) => [e.type, e.name === '']))));
  // The limits set: a key present is a limit, null while its exact entry says nothing usable.
  let limits = $state<Record<string, number | null>>(untrack(() => Object.fromEntries(Object.entries(quota?.values ?? {}).map(([k, v]) => [k, limitShown(k, v)]))));

  const parts = $derived<string[]>(kind === 'user+client-id' ? ['user', 'client-id'] : [kind]);
  const keys = $derived(quotaKeys(kind));
  const kinds = $derived<Choice<QuotaKind>[]>(
    (['user', 'client-id', 'ip', 'user+client-id'] as const).map((v) => ({ value: v, text: v === 'user+client-id' ? t('quota.kind.both') : v })),
  );

  const entity = $derived<QuotaEntity[]>(parts.map((type) => ({ type: type as QuotaEntity['type'], name: defaults[type] ? '' : (names[type] ?? '').trim() })));
  const named = $derived(entity.every((e, i) => e.name !== '' || defaults[parts[i]]));
  // A quota is set for what the form shows: the keys it does not take are left out.
  const set = $derived(Object.entries(limits).filter(([k]) => keys.includes(k)));

  const request = $derived.by((): ActionBody | null => {
    if (!named) return null;
    if (remove) return { kind: 'quota.delete', entity };
    if (!set.length || set.some(([, v]) => v === null)) return null;
    return { kind: 'quota.set', entity, limits: Object.fromEntries(set.map(([k, v]) => [k, limitSent(k, v as number, quota?.values[k as keyof Quota['values']])])) };
  });

  function toggle(k: string, on: boolean) {
    if (!on) {
      limits = Object.fromEntries(Object.entries(limits).filter(([key]) => key !== k));
    } else limits = { ...limits, [k]: NOTCHES[k][2] ?? NOTCHES[k][0] };
  }
  const title = $derived(remove ? t('quota.title.delete', { entity: entityWords(entity) }) : quota ? t('quota.title.change', { entity: entityWords(entity) }) : t('quota.title.set'));
</script>

{#if remove}
  <ActionPanel {cluster} {title} help={t('quota.help.delete')} {request} label={t('quota.confirm.delete')} {onclose} />
{:else}
<ActionPanel {cluster} {title} help={t('quota.help.set')} {request} label={t('quota.confirm.set')} {onclose}>
  {#if !quota}
    <Blocks label={t('quota.kind')} choices={kinds} value={kind} onchange={(v) => (kind = v)} name="quota-kind" />
  {/if}
  {#each parts as type (type)}
    <label class="grow">{type}
      <input type="text" autocomplete="off" spellcheck="false" disabled={!!quota || defaults[type]} bind:value={names[type]} data-testid={`quota-name-${type}`} />
    </label>
    {#if !quota}
      <label class="check"><input type="checkbox" bind:checked={defaults[type]} data-testid={`quota-default-${type}`} /> {t('quota.default')}</label>
    {/if}
  {/each}
  {#each keys as k (k)}
    <label class="check"><input type="checkbox" checked={k in limits} onchange={(e) => toggle(k, e.currentTarget.checked)} data-testid={`quota-set-${k}`} /> <span class="mono">{k}</span></label>
    {#if k in limits}
      <StepSlider
        label={t(`quota.key.${k}` as Key)}
        marks={NOTCHES[k]}
        value={limits[k]}
        onchange={(v) => (limits = { ...limits, [k]: v })}
        words={(v) => said(k, v)}
        exact={{ unit: unit(k), decimals: inBytes(k) }}
        name={`quota-${k}`}
      />
    {/if}
  {/each}
</ActionPanel>
{/if}
