<script lang="ts">
  // The server of Koncierge does not answer this browser. Neutral (grey, hatched: an unplugged socket), never red nor orange: it is
  // not a failure of a cluster. It says what is known (the hour of the last state received) and what is not (everything else),
  // and when the next try comes. The content under it stays, frozen: it may serve during the incident.
  import { health } from '../lib/health.svelte';
  import { t } from '../lib/i18n';
  import { timeOfDay } from '../lib/format';

  let now = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const left = $derived(Math.max(0, Math.ceil((health.nextAt - now) / 1000)));
</script>

<div class="srvban" role="status" data-testid="server-down">
  <svg viewBox="0 0 24 24" width="26" height="26" aria-hidden="true">
    <path d="M9 3v5M15 3v5" class="pin" />
    <path d="M6 8h12v4a6 6 0 0 1-12 0V8Z" class="plug" />
    <path d="M12 18v3" class="pin" />
    <path d="M4 4l16 16" class="cut" />
  </svg>
  <div class="tx">
    <b>{t('kh.down.title')}</b>
    <span class="muted">
      {health.lastOkAt ? t('kh.down.since', { since: timeOfDay(health.lastOkAt, true) }) : t('kh.down.never')}
      {t('kh.down.unknown')}
    </span>
    <span class="muted">{t('kh.down.notClusters')}</span>
  </div>
  <div class="retry">
    <span>{left > 0 ? t('kh.down.next', { s: left }) : t('kh.down.trying')}</span>
    <button type="button" onclick={() => health.retryNow()} data-testid="server-down-retry">{t('kh.down.now')}</button>
  </div>
</div>

<style>
  /* In the frame the banner is above line 1, in the flow of the page. */
  .srvban {
    position: static;
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 0.7rem 1.25rem;
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 15%, var(--surface)) 0 10px, color-mix(in srgb, var(--muted) 7%, var(--surface)) 10px 20px);
    border-bottom: 1px solid var(--border-strong);
    color: var(--text);
  }
  .tx {
    flex: 1;
    min-width: 0;
    display: grid;
    gap: 0.1rem;
    font-size: 0.9rem;
  }
  .tx b {
    font-size: 1rem;
  }
  .retry {
    display: grid;
    gap: 0.25rem;
    justify-items: end;
    font-size: 0.8rem;
    color: var(--muted);
    flex: none;
  }
  svg {
    flex: none;
  }
  .plug {
    fill: var(--pic-paper);
    stroke: var(--pic-line);
    stroke-width: 1.4;
    stroke-linejoin: round;
  }
  .pin {
    stroke: var(--pic-line);
    stroke-width: 1.6;
    stroke-linecap: round;
  }
  .cut {
    stroke: var(--muted);
    stroke-width: 1.6;
    stroke-linecap: round;
  }
</style>
