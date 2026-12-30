<script lang="ts">
  // The end of an add (202 {id, restart}): Koncierge restarts, then the id shows in GET /clusters, which is asked every 2 s for 60 s.
  import { api } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { href } from '../../lib/router.svelte';
  import { t } from '../../lib/i18n';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';

  let { id, restart }: { id: string; restart: boolean } = $props();

  const EVERY_MS = 2000;
  const GIVE_UP_S = 60;
  // 'wait' while it polls, 'done' once the id shows, 'failed' after 60 s, 'manual' when Koncierge cannot restart by itself.
  let phase = $state<'wait' | 'done' | 'failed' | 'rejected' | 'manual'>(untrackedStart());
  let seconds = $state(0);
  let round = $state(0);

  function untrackedStart() {
    return restart ? 'wait' : 'manual';
  }

  // True once the id shows; `up` says Koncierge answered, which tells a refused configuration (up, no id) from a restart still going.
  let up = false;
  // True once a call failed: Koncierge was down, so it did restart (an answer without the id is then a refusal at startup).
  let wentDown = false;
  async function seen(): Promise<boolean> {
    try {
      const list = await api.clusters();
      up = true;
      return list.some((c) => c.id === id);
    } catch {
      up = false; // the server is down while it restarts
      wentDown = true;
      return false;
    }
  }
  async function finish() {
    await clusters.load();
    phase = 'done';
  }
  async function check() {
    if (await seen()) await finish();
  }

  $effect(() => {
    round; // a retry starts a new run
    if (phase !== 'wait') return;
    const from = Date.now();
    let stopped = false;
    const timer = setInterval(async () => {
      seconds = Math.round((Date.now() - from) / 1000);
      if (seconds >= GIVE_UP_S) {
        clearInterval(timer);
        phase = up && wentDown ? 'rejected' : 'failed';
        return;
      }
      if (await seen()) {
        clearInterval(timer);
        if (!stopped) await finish();
      }
    }, EVERY_MS);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  });
  function retry() {
    seconds = 0;
    phase = 'wait';
    round++;
  }
</script>

<div class="end" data-testid="wizard-added" data-phase={phase}>
  {#if phase === 'wait'}
    <h2><Icon name="pic-kafka" size={28} />{t('wizard.added.restarting')}</h2>
    <div class="prog">
      <div><span class="ok">✓</span>{t('wizard.added.saved', { id })}</div>
      <div><span class="spin"></span>{t('wizard.added.restart')}<span class="count" data-testid="wizard-added-count">{seconds} s</span></div>
    </div>
    <p class="muted">{t('wizard.added.back')}<Info text={t('wizard.added.backHelp')} /></p>
  {:else if phase === 'rejected'}
    <h2><Icon name="pic-kafka" size={28} />{t('wizard.added.rejectedTitle', { id })}</h2>
    <div class="prog">
      <div><span class="ok">✓</span>{t('wizard.added.saved', { id })}</div>
      <div><span class="bad">✗</span>{t('wizard.added.rejected')}</div>
    </div>
    <div class="foot"><button onclick={retry} data-testid="wizard-added-retry">{t('wizard.added.retry')}</button></div>
  {:else if phase === 'failed'}
    <h2><Icon name="pic-kafka" size={28} />{t('wizard.added.failed')}</h2>
    <div class="prog">
      <div><span class="ok">✓</span>{t('wizard.added.saved', { id })}</div>
      <div><span class="bad">✗</span>{t('wizard.added.noAnswer')}</div>
    </div>
    <p class="muted">{t('wizard.added.failedHint')}</p>
    <div class="foot"><button onclick={retry} data-testid="wizard-added-retry">{t('wizard.added.retry')}</button></div>
  {:else if phase === 'manual'}
    <h2><Icon name="pic-kafka" size={28} />{t('wizard.added.manualTitle', { id })}</h2>
    <div class="prog">
      <div><span class="ok">✓</span>{t('wizard.added.saved', { id })}</div>
      <div><span class="warn">⚠</span>{t('wizard.added.manual')}<Info text={t('wizard.added.manualHelp')} /></div>
    </div>
    <div class="foot"><button onclick={check} data-testid="wizard-added-check">{t('wizard.added.check')}</button></div>
  {:else}
    <h2><Icon name="pic-kafka" size={28} />{t('wizard.added.followed', { id })}</h2>
    <div class="prog">
      <div><span class="ok">✓</span>{t('wizard.added.saved', { id })}</div>
      <div><span class="ok">✓</span>{t('wizard.added.collecting')}</div>
    </div>
    <div class="foot"><a class="btn primary" href={href(`/c/${encodeURIComponent(id)}`)} data-testid="wizard-added-open">{t('wizard.added.open', { id })}</a></div>
  {/if}
</div>

<style>
  .end { max-width: 480px; margin: var(--s5) auto; padding: var(--s4) var(--s5); background: var(--surface); border: 1px solid var(--border-strong); border-radius: var(--r2); }
  h2 { display: flex; align-items: center; gap: var(--s2); margin-top: 0; }
  .prog > div { display: flex; align-items: center; gap: var(--s3); padding: var(--s1) 0; }
  .ok { color: var(--ok); }
  .bad { color: var(--bad); }
  .warn { color: var(--warn); }
  .count { margin-left: auto; color: var(--muted); }
  .spin { width: 12px; height: 12px; border: 2px solid var(--border-strong); border-top-color: var(--accent); border-radius: 50%; display: inline-block; animation: wspin 1s linear infinite; }
  @keyframes wspin { to { transform: rotate(360deg); } }
  .foot { display: flex; justify-content: flex-end; margin-top: var(--s4); }
</style>
