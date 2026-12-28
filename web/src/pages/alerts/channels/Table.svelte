<script lang="ts">
  // The channels as a table; a row opens its channel at the right.
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { t, type Key } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import type { Channel, Screen } from './read';
  import { every, nameOf, stateShort, type Words } from './top';

  let { screen, chosen, words, onpick }: { screen: Screen; chosen?: string; words: Words; onpick: (id: string) => void } = $props();

  const at = (ms: number) => (new Date(ms).toDateString() === new Date(screen.at).toDateString() ? words.hour(ms) : words.day(ms));
  const notRead = (c: Channel, v: number | undefined) => (c.kind === 'unread' || v === undefined ? t('chan.d.notRead') : v);
  const columns = $derived<Column<Channel>[]>([
    { id: 'name', label: t('chan.col.channel'), text: (c) => nameOf(c, words) },
    { id: 'to', label: t('chan.d.to'), text: (c) => c.setting.destination },
    { id: 'state', label: t('chan.d.state'), text: (c) => stateShort(c, screen, words), tone: (c) => (c.tone === 'mute' ? undefined : c.tone) },
    { id: 'min', label: t('chan.d.min'), text: (c) => t(`events.severity.${c.setting.min_severity}` as Key) },
    { id: 'every', label: t('chan.d.every'), fold: true, text: (c) => every(c.setting.reminder_ms, words) },
    { id: 'hour', label: t('chan.col.hour'), num: true, fold: true, text: (c) => c.setting.max_per_hour || t('chan.col.noLimit') },
    { id: 'sent', label: screen.countedSince === undefined ? t('chan.col.sent') : t('chan.col.sentSince', { at: at(screen.countedSince) }), num: true, text: (c) => notRead(c, c.sent) },
    { id: 'waiting', label: t('chan.col.waiting'), num: true, text: (c) => notRead(c, c.waiting), tone: (c) => (c.waiting ? 'bad' : undefined) },
    { id: 'last', label: t('chan.d.last'), num: true, fold: 'wide', text: (c) => (c.kind === 'unread' ? t('chan.d.notRead') : c.last ? at(c.last) : t('chan.d.never')) },
  ]);
</script>

{#snippet first(c: Channel)}
  <span class="who">
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.25" aria-hidden="true">{@html c.setting.kind === 'webhook' ? pictos.plug : pictos.mail}</svg>
    <b>{nameOf(c, words)}</b>
  </span>
{/snippet}

<DataTable {columns} rows={screen.channels} cle={(c) => c.id} name={first} sort="" down onsort={() => {}} testid="channels-table" choisi={chosen} onchoisi={onpick} rowAttrs={(c) => ({ 'data-testid': 'alert-channel', 'data-channel': c.id })} />

<style>
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    overflow-wrap: anywhere;
  }
</style>
