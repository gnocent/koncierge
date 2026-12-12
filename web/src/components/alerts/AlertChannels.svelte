<script lang="ts">
  // The channels of the notifications: where each goes, the least severity it hears, the interval of its reminders, and a button that
  // sends a test message. A super administrator writes the settings (alerts.notify, in force without a restart); the others read them.
  // Every failure is said by its class, never by the text of an error or an address.
  import { untrack } from 'svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import Info from '../Info.svelte';
  import ChannelCard from '../exploitation/ChannelCard.svelte';
  import ChannelTemplate from './ChannelTemplate.svelte';
  import { alertError, channelLabel } from '../../lib/alerts';
  import { api, ApiError, type ChannelSetting, type ChannelTrial, type ChannelType, type EventSeverity } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { CAP_MAX, CHANNEL_TYPES, TEMPLATE_START, capChoices, capValid, withChannel, type ChannelEntry } from '../../lib/channels';
  import { duration, timeOfDay } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { session } from '../../lib/session.svelte';
  import { settingsApi } from '../../lib/settings';

  let {
    cluster,
    settings,
    publicUrl,
    minDurationMs,
    onchanged,
    onclose,
  }: { cluster: string; settings: ChannelSetting[]; publicUrl: string; minDurationMs: number; onchanged: () => void; onclose: () => void } = $props();

  const canWrite = $derived(!!session.info?.super);
  const canTry = $derived(clusters.operates(cluster));
  let busy = $state(false);
  let notice = $state('');
  let failure = $state('');
  // Typed by the person, from the value read when the panel opens.
  let address = $state(untrack(() => publicUrl));
  let trials = $state<Record<string, { at: number; res?: ChannelTrial; busy?: boolean; gone?: boolean }>>({});

  const severities: Choice<EventSeverity>[] = $derived([
    { value: 'info', text: t('events.severity.info') },
    { value: 'warn', text: t('events.severity.warn') },
    { value: 'severe', text: t('events.severity.severe') },
  ]);
  const types: Choice<ChannelType>[] = $derived(CHANNEL_TYPES.map((v) => ({ value: v, text: t(`al.ch.type.${v}` as Key) })));
  // The cap: the steps, the value set when it is none of them, and "Autre…" which opens the field to type one.
  const OTHER = -1;
  let typing = $state<Record<string, string | undefined>>({});
  const capBlocks = (cur: number): Choice<number>[] => [
    ...capChoices(cur).map((n) => ({ value: n, text: n === 0 ? t('al.ch.cap.none') : String(n) })),
    { value: OTHER, text: t('al.ch.cap.other') },
  ];
  // The type Gabarit chosen with no template saved: the editor opens, nothing is sent until a valid one is saved.
  let editing = $state<Record<string, boolean>>({});
  // The folded settings of a card, opened by « Prévisualiser » (the preview is in them).
  let opened = $state<Record<string, boolean>>({});
  const shownType = (c: ChannelSetting): ChannelType => (editing[c.channel] ? 'template' : c.type || 'generic');
  const pickType = (c: ChannelSetting, v: ChannelType) => {
    editing[c.channel] = v === 'template' && !c.template;
    if (!editing[c.channel]) setChannel(c, { type: v });
  };
  async function saveTemplate(c: ChannelSetting, template: string) {
    await setChannel(c, { type: 'template', template });
    if (!failure) editing[c.channel] = false;
  }
  const typedCap = (ch: string) => Number(typing[ch]);
  // An empty field is not a cap: it would read as 0, which removes it. Removing it is the block "Aucun".
  const typedOk = (ch: string) => typing[ch] != null && String(typing[ch]).trim() !== '' && capValid(typedCap(ch));
  // The intervals offered, in ms; one that is set and is not among them gets its own block.
  const STEPS = [0, 5 * 60_000, 15 * 60_000, 60 * 60_000, 4 * 60 * 60_000];
  const goDuration = (ms: number) => (ms === 0 ? '0' : ms % 3_600_000 === 0 ? `${ms / 3_600_000}h` : `${ms / 60_000}m`);
  const everyChoices = (cur: number): Choice<number>[] =>
    [...new Set([...STEPS, cur])].sort((a, b) => a - b).map((ms) => ({ value: ms, text: ms === 0 ? t('al.ch.every.none') : duration(ms) }));

  /** Writes the setting of one channel (or the address) in the section alerts, on the version read just before. */
  async function write(change: (notify: { public_url?: string; channels?: ChannelEntry[] }) => void) {
    if (busy || !canWrite) return;
    busy = true;
    failure = notice = '';
    try {
      const cur = await settingsApi.section('alerts');
      const value = (cur.value ?? {}) as { notify?: { public_url?: string; channels?: ChannelEntry[] } };
      value.notify ??= {};
      change(value.notify);
      await settingsApi.save('alerts', { value, base_version: cur.base_version });
      notice = t('al.ch.saved');
      onchanged();
    } catch (e) {
      failure = t('al.ch.save.failed', { why: alertError(e) });
    } finally {
      busy = false;
    }
  }

  // The entry read is kept whole (type, template, cap): the change is laid over it.
  const setChannel = (c: ChannelSetting, change: Partial<ChannelEntry>) =>
    write((n) => {
      n.channels = withChannel(n.channels, c.channel, { min_severity: c.min_severity, reminder: goDuration(c.reminder_ms), ...change });
    });

  async function trial(ch: string) {
    trials[ch] = { at: Date.now(), busy: true };
    try {
      trials[ch] = { at: Date.now(), res: await api.channelTest(ch) };
    } catch (e) {
      trials[ch] = { at: Date.now(), gone: e instanceof ApiError && e.status === 404, res: { ok: false, duration_ms: 0, reason: 'other' } };
    }
  }
</script>

<section class="panel zone chpan" aria-label={t('al.ch.panel')} data-testid="alert-channels-panel">
  <div class="head">
    <h2>{t('al.ch.panel')}</h2>
    <button type="button" onclick={onclose} data-testid="alert-channels-close">{t('al.ch.close')}</button>
  </div>
  {#if !canWrite}<p class="muted small" data-testid="alert-channels-readonly">{t('al.ch.panel.read')}</p>{/if}
  <div class="chgrid">
  {#each settings as c (c.channel)}
    {@const tr = trials[c.channel]}
    <ChannelCard setting={c} canPreview={canWrite && c.kind === 'webhook'} {canTry} trying={!!tr?.busy} ontry={() => trial(c.channel)} onpreview={() => (opened[c.channel] = true)}>
      {#snippet children()}
        <div class="chf">
          {#if canWrite}
            <Blocks label={t('al.ch.min')} choices={severities} value={c.min_severity} onchange={(v) => setChannel(c, { min_severity: v })} name={`channel-min-${c.channel}`} />
          {:else}
            <span class="sl">{t('al.ch.min')}</span> <b data-testid="channel-min-read">{t(`events.severity.${c.min_severity}` as Key)}</b>
          {/if}
          <Info text={t('al.ch.min.tip')} />
        </div>
        <div class="chf">
          {#if canWrite}
            <Blocks label={t('al.ch.every')} choices={everyChoices(c.reminder_ms)} value={c.reminder_ms} onchange={(v) => setChannel(c, { reminder: goDuration(v) })} name={`channel-every-${c.channel}`} />
          {:else}
            <span class="sl">{t('al.ch.every')}</span> <b data-testid="channel-every-read">{c.reminder_ms ? duration(c.reminder_ms) : t('al.ch.every.none')}</b>
          {/if}
          <Info text={t('al.ch.every.tip')} />
        </div>
      {/snippet}
      {#snippet result()}
        {#if tr && !tr.busy && tr.res}
          <span class="res" class:ko={!tr.res.ok} data-testid="channel-result" data-ok={tr.res.ok}>
            {#if tr.gone}{t('al.ch.try.no')}
            {:else if tr.res.ok}{t('al.ch.try.ok', { at: timeOfDay(tr.at), d: duration(tr.res.duration_ms), detail: tr.res.detail ? ` (${tr.res.detail})` : '' })}
            {:else}{t('al.ch.try.ko', { at: timeOfDay(tr.at), why: t(`al.reason.${tr.res.reason ?? 'other'}` as Key), detail: tr.res.detail ? ` (${tr.res.detail})` : '' })}{/if}
          </span>
        {/if}
      {/snippet}
      {#snippet detail()}
      <details class="chd det" data-testid="channel-detail" bind:open={opened[c.channel]}>
        <summary>
          <span>{t('al.ch.detail')}{#if c.kind === 'webhook'} · <b data-testid="channel-sum-type">{t(`al.ch.type.${shownType(c)}` as Key)}</b>{/if}</span>
          {#if c.capped}
            <span class="res" data-testid="channel-capped">{t(c.capped.n === 1 ? 'al.ch.capped1' : 'al.ch.capped', { n: c.capped.n, at: timeOfDay(c.capped.until) })}</span>
          {/if}
        </summary>
        <div class="detin">
      {#if c.kind === 'webhook'}
        <div class="chf chd">
          {#if canWrite}
            <Blocks label={t('al.ch.type')} choices={types} value={shownType(c)} onchange={(v) => pickType(c, v)} name={`channel-type-${c.channel}`} />
          {:else}
            <span class="sl">{t('al.ch.type')}</span> <b data-testid="channel-type-read">{t(`al.ch.type.${c.type || 'generic'}` as Key)}</b>
            {#if c.type === 'template'}<span class="muted small" data-testid="channel-template-read">{t('al.ch.tpl.read')}</span>{/if}
          {/if}
          <Info text={t('al.ch.type.tip')} />
        </div>
        <div class="chf chd" data-testid="channel-headers">
          <span class="sl">{t('al.ch.headers')}</span>
          <b class="mono small">{c.header_names?.length ? c.header_names.join(', ') : t('al.ch.headers.none')}</b>
          <Info text={t('al.ch.headers.tip')} />
          {#if canWrite && c.header_files}
            {#each Object.entries(c.header_files) as [name, path] (name)}
              <span class="muted small" data-testid="channel-header-file">{t('al.ch.headers.file', { name, path })}</span>
            {/each}
          {/if}
        </div>
      {/if}
      <div class="chf chd">
        {#if canWrite}
          <Blocks label={t('al.ch.cap')} choices={capBlocks(c.max_per_hour)} value={typing[c.channel] !== undefined ? OTHER : c.max_per_hour}
            onchange={(v) => (v === OTHER ? (typing[c.channel] = String(c.max_per_hour || '')) : ((typing[c.channel] = undefined), setChannel(c, { max_per_hour: v })))} name={`channel-cap-${c.channel}`} />
          {#if typing[c.channel] !== undefined}
            <form class="capform" onsubmit={(e) => (e.preventDefault(), typedOk(c.channel) && (setChannel(c, { max_per_hour: typedCap(c.channel) }), (typing[c.channel] = undefined)))}>
              <input type="number" min="0" max={CAP_MAX} bind:value={typing[c.channel]} aria-label={t('al.ch.cap.value')} data-testid="channel-cap-input" />
              <button type="submit" disabled={busy || !typedOk(c.channel)} data-testid="channel-cap-set">{t('al.ch.cap.set')}</button>
              {#if typing[c.channel] == null || String(typing[c.channel]).trim() === ''}<span class="muted small" data-testid="channel-cap-empty">{t('al.ch.cap.empty')}</span>{/if}
            </form>
          {/if}
        {:else}
          <span class="sl">{t('al.ch.cap')}</span> <b data-testid="channel-cap-read">{c.max_per_hour ? c.max_per_hour : t('al.ch.cap.none')}</b>
        {/if}
        <Info text={t('al.ch.cap.tip')} />
      </div>
      {#if canWrite && c.kind === 'webhook'}
        <div class="chf chd"><ChannelTemplate channel={c.channel} type={shownType(c)} template={c.template || TEMPLATE_START} {busy} onsave={(x) => saveTemplate(c, x)} /></div>
      {/if}
        </div>
      </details>
      {/snippet}
    </ChannelCard>
  {/each}
  </div>
  {#if !settings.length}
    <p class="muted" data-testid="alert-channels-none">{t('al.ch.none.set')}</p>
  {/if}
  <p class="muted small" data-testid="alert-channels-delay">{t('al.ch.delay', { d: duration(minDurationMs + 35_000), m: duration(minDurationMs) })}</p>
  {#if canWrite}
    <form class="pub" onsubmit={(e) => (e.preventDefault(), write((n) => (n.public_url = address.trim() || undefined)))}>
      <label>{t('al.ch.public')}<Info text={t('al.ch.public.tip')} />
        <input bind:value={address} placeholder="https://koncierge.exemple.local" data-testid="channels-public-url" />
      </label>
      <button type="submit" disabled={busy} data-testid="channels-public-save">{t('al.ch.public.save')}</button>
    </form>
  {/if}
  {#if notice}<p class="muted" data-testid="alert-channels-saved">{notice}</p>{/if}
  {#if failure}<p class="banner warn" data-testid="alert-channels-failed">{failure}</p>{/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .chgrid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 24rem), 1fr));
    gap: var(--s3);
    padding-top: var(--s2);
  }
  .det > summary {
    cursor: pointer;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    align-items: baseline;
    font-size: var(--t1);
  }
  .detin {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding-top: var(--s2);
  }
  .capform {
    display: inline-flex;
    gap: var(--s1);
    margin-left: var(--s1);
  }
  .capform input {
    width: 6rem;
  }
  .sl {
    font-size: var(--t1);
    color: var(--muted);
  }
  .res {
    font-size: var(--t1);
    line-height: 1.35;
  }
  .res.ko {
    color: var(--bad-ink);
  }
  .pub {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: flex-end;
    margin-top: var(--s1);
  }
  .pub label {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    flex: 1 1 22rem;
  }
</style>
