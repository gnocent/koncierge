<script lang="ts">
  // « Enregistrer cette lecture »: the address of the reading on screen (its window and the filters that were typed, never a message) under a
  // name, for the person alone or for the team. The choice is two blocks, not a list.
  import { api } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { refusal } from '../../lib/messages/savedText';
  import type { Address } from '../../lib/messages/address';
  import { modeOfAddress } from '../../lib/messages/address';

  let { cluster, name, addr, onsaved }: { cluster: string; name: string; addr: Address; onsaved: () => void } = $props();

  /** The address of a reading as a saved reading keeps it: the mode, the partition, the window, the filters typed and the formats. */
  export function specOf(a: Address): Record<string, unknown> {
    const window: Record<string, string | number> = {};
    const put = (k: string, v: string | number | undefined) => {
      if (v !== undefined && v !== '') window[k] = v;
    };
    put('from', a.fromSpan ? undefined : a.from);
    put('from_span', a.fromSpan);
    put('until', a.until);
    put('offset', a.offset);
    put('until_offset', a.untilOffset);
    put('last', a.last);
    if (a.around !== undefined) {
      put('around', a.around);
      put('before', a.aroundBefore);
      put('after', a.aroundAfter);
    }
    if (a.limit !== 100) put('limit', a.limit);
    const keep = (o: Record<string, string>) => Object.fromEntries(Object.entries(o).filter(([, v]) => v));
    const filters = keep({ key: a.key, value: a.value, header: a.header, field: a.field, decoded: a.decoded, where: a.where });
    const formats = keep({ key_as: a.keyAs, value_as: a.valueAs });
    return {
      mode: modeOfAddress(a),
      partition: a.parts ?? (a.everyPart ? 'all' : a.partition),
      ...(Object.keys(window).length ? { window } : {}),
      ...(Object.keys(filters).length ? { filters } : {}),
      ...(Object.keys(formats).length ? { formats } : {}),
    };
  }

  let label = $state('');
  let shared = $state(false);
  let failure = $state('');
  let busy = $state(false);

  async function save() {
    if (busy || !label.trim()) return;
    failure = '';
    if ([addr.key, addr.value, addr.header, addr.field, addr.decoded].some((f) => (f ?? '').length > 256)) {
      failure = t('msgsaved.refused.filterLong');
      return;
    }
    busy = true;
    try {
      await api.saveReading(cluster, name, { name: label, shared, spec: specOf(addr) });
      label = '';
      onsaved();
    } catch (e) {
      failure = refusal(e);
    } finally {
      busy = false;
    }
  }
</script>

{#if addr.placed}
  <form class="bk" onsubmit={(e) => (e.preventDefault(), save())} data-testid="save-read">
    <b>{t('msgsaved.save')}</b>
    <input type="text" bind:value={label} maxlength="80" placeholder={t('msgsaved.name')} aria-label={t('msgsaved.name')} data-testid="save-name" />
    <span class="blocks" role="group" aria-label={t('msgsaved.scopeHelp')} title={t('msgsaved.scopeHelp')}>
      <button type="button" aria-pressed={!shared} onclick={() => (shared = false)} data-testid="save-scope-me">{t('msgsaved.scopeMe')}</button>
      <button type="button" aria-pressed={shared} onclick={() => (shared = true)} data-testid="save-scope-team">{t('msgsaved.scopeTeam')}</button>
    </span>
    <button type="submit" class="act" disabled={busy || !label.trim()} data-testid="save-submit">{t('msgsaved.submit')}</button>
    {#if failure}<small class="muted" role="alert" data-testid="save-failure">{failure}</small>{/if}
  </form>
{/if}

<style>
  .bk {    display: grid;    gap: var(--s1);    align-content: start;    padding: var(--s2) var(--s3);    border: 1px dashed var(--border-strong, var(--border));    border-radius: var(--r2);    background: var(--surface);  }
  .blocks {    display: inline-flex;    gap: var(--s1);  }
  .blocks button[aria-pressed='true'] {    border-color: var(--accent);    background: color-mix(in srgb, var(--accent) 12%, var(--surface));    font-weight: 600;  }
  .act {    justify-self: start;  }
</style>
