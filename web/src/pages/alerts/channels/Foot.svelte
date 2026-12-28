<script lang="ts">
  // Under the drawing: from a threshold crossed to the message, to scale, and the public address the links of the messages are made of.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import Info from '../../../components/Info.svelte';
  import { t } from '../../../lib/i18n';
  import type { Screen } from './read';
  import { capNote, minutes, worstDelay, type Words } from './top';

  let { screen, canWrite, busy, onpublic }: { screen: Screen; canWrite: boolean; busy: boolean; onpublic: (url: string) => void } = $props();

  const capped = $derived(capNote(screen, { t } as Words));

  const delay = $derived(screen.delay);
  const worst = $derived(worstDelay(screen));
  const saved = $derived(screen.publicUrl);
  let editing = $state(false);
  let address = $state('');
  function open() {
    address = saved;
    editing = true;
  }
  function save(e: SubmitEvent) {
    e.preventDefault();
    onpublic(address.trim());
    editing = false;
  }
</script>

<div class="foot">
  <section data-testid="alert-channels-delay">
    <h3><CurveIcon name="stopwatch" size={16} /> {worst === null ? t('chan.foot.unmeasured') : t('chan.foot.delay', { d: minutes(worst) })}{#if capped}{' '}<Info text={capped} />{/if}</h3>
    {#if delay}
      <div class="bar" aria-hidden="true">
        <i style="flex-grow:{delay.hold_ms}"></i><i style="flex-grow:{delay.watch_ms}"></i><i style="flex-grow:{delay.send_ms}"></i>
      </div>
      <p><span>{delay.rule ? t('chan.foot.rule', { name: delay.rule, d: minutes(delay.hold_ms) }) : t('chan.foot.holds', { d: minutes(delay.hold_ms) })}</span><span>{t('chan.foot.sends', { watch: minutes(delay.watch_ms), send: minutes(delay.send_ms) })}</span></p>
    {/if}
  </section>
  <section>
    <h3><CurveIcon name="chain" size={16} /> {t('chan.foot.url')} <Info text={t('al.ch.public.tip')} /></h3>
    {#if editing}
      <form onsubmit={save}>
        <input bind:value={address} placeholder="https://koncierge.exemple.local" aria-label={t('chan.foot.url')} data-testid="channels-public-url" />
        <button type="submit" class="act" disabled={busy} data-testid="channels-public-save">{t('al.ch.public.save')}</button>
      </form>
    {:else}
      <div class="line">
        <span class="url" class:none={!saved}>{saved || t('chan.foot.noUrl')}</span>
        {#if canWrite}<button type="button" class="act" onclick={open} data-testid="channels-public-set">{t('chan.foot.set')}</button>{/if}
      </div>
    {/if}
  </section>
</div>

<style>
  .foot {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 24rem), 1fr));
    gap: var(--s2);
    padding: var(--s2) var(--s3);
  }
  section {
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .bar {
    display: flex;
    gap: var(--s1);
    height: 14px;
  }
  .bar i {
    flex-basis: 6px;
    border: 1px solid var(--series-1);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-1) 14%, transparent), color-mix(in srgb, var(--series-1) 40%, transparent));
  }
  p {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    margin: var(--s1) 0 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .line,
  form {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .url,
  input {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .url.none {
    color: var(--muted);
  }
</style>
