<script lang="ts">
  // The decision of the open request: what changed since it was asked, the name to type again, approve, refuse, or withdraw one's own.
  // It only shows what `gate` says: nothing here decides.
  import { shut, type Gate, type Gesture } from '../../pages/approvals/decide';
  import { t } from '../../lib/i18n';

  let {
    gate,
    typed = $bindable(),
    why = $bindable(),
    busy,
    decide,
  }: {
    gate: Gate;
    typed: string;
    why: string;
    busy: Gesture | null;
    decide: (what: Gesture) => void | Promise<void>;
  } = $props();

  const closed = $derived(shut(gate, { typed, why, busy }));
  const parts = $derived(t('approval.retype', { name: '\u0000' }).split('\u0000'));
</script>

{#if gate.view === 'decide'}
  <section class="panel decide" tabindex="-1" data-testid="approval-decide">
    {#if gate.diff && gate.approve !== 'blocked'}
      <p class="banner warn" data-testid="approval-changed">{t(gate.diff === 'changed' ? 'approval.changed' : 'approval.maybeChanged')}</p>
    {/if}
    {#if gate.destructive && gate.approve !== 'blocked' && gate.approve !== 'nopreview'}
      <label class="field">
        <span>{parts[0]}<code>{gate.name}</code>{parts[1]}</span>
        <input type="text" autocomplete="off" spellcheck="false" bind:value={typed} data-testid="approval-typed" />
      </label>
    {/if}
    <div class="sub">
      <button class="go solid" class:danger={gate.destructive} disabled={closed.approve} onclick={() => decide('approve')} data-testid="approval-approve">{busy === 'approve' ? t('approval.approving') : t('approval.approve')}</button>
      <span class="muted small">{gate.approve === 'mute' ? t('approval.bar.mute') : t('approval.approveNote')}</span>
    </div>
    <!-- The button goes with its field: whoever writes the reason sees what sends it. -->
    <div class="refusal" onfocusin={(e) => e.currentTarget.scrollIntoView({ block: 'nearest' })}>
      <label class="field">
        <span>{t('approval.refuseReason')}</span>
        <input type="text" maxlength="200" autocomplete="off" bind:value={why} data-testid="approval-refuse-reason" />
      </label>
      <div class="sub">
        <button disabled={closed.refuse} onclick={() => decide('refuse')} data-testid="approval-refuse">{t('approval.refuse')}</button>
      </div>
    </div>
  </section>
{:else if gate.view === 'withdraw'}
  <div class="sub" tabindex="-1" data-testid="approval-withdraw-zone">
    <button disabled={closed.withdraw} onclick={() => decide('withdraw')} data-testid="approval-withdraw">{t('approval.withdraw')}</button>
  </div>
{/if}

<style>
  .decide {
    display: grid;
    gap: var(--s2);
    margin: var(--s2) 0;
    padding: var(--s2) var(--s3);
  }
  .decide .banner {
    margin: 0;
  }
  .refusal {
    display: grid;
    gap: var(--s2);
    scroll-margin: var(--s5);
  }
  .field {
    display: grid;
    gap: var(--s1);
    max-width: 40rem;
    font-size: var(--t2);
  }
  .field input {
    border-color: var(--accent);
    padding: var(--s2) var(--s3);
  }
  .field code {
    font-family: var(--mono);
    font-weight: 600;
    user-select: all;
  }
  .field input {
    font-family: var(--mono);
  }
  .sub {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2) var(--s3);
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    font-weight: 600;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
  .solid {
    padding: var(--s2) var(--s4);
    border-radius: var(--r2);
  }
  .go.danger {
    border-color: var(--bad);
    background: var(--bad);
    color: var(--surface);
  }
  .go:disabled {
    opacity: 0.42;
  }
</style>
