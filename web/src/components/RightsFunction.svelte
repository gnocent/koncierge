<script lang="ts">
  // One function of Koncierge on a cluster, as a card: its pictogram, its name, its state in a word and a shape (the colour is never alone), then
  // each right it asks as a pill (Operation · resource): held, missing, held for some of the objects seen only, or unknown, which is never shown as
  // missing; then a line that says the effect (what the function gives, and what lacks when it lacks). A function that lacks a right carries the
  // line of kafka-acls that grants it, ready to copy. A gesture that the configuration closed is "shut on purpose": no line, no lack.
  import CurveIcon from './CurveIcon.svelte';
  import type { FunctionRights, RightNeed } from '../lib/api';
  import { copyText } from '../lib/clipboard';
  import { t, tk } from '../lib/i18n';
  import { functionPicto, needLabel } from '../lib/rights';
  import { tip } from '../lib/tip';

  let { fn }: { fn: FunctionRights } = $props();

  let copied = $state('');
  const label = needLabel;
  const suffix = (n: RightNeed) => (n.state === 'granted' ? '' : n.state === 'partial' && n.of ? ` ${n.have ?? 0}/${n.of}` : ` ${t(`kr.need.${n.state}` as 'kr.need.missing')}`);
  const bubble = (n: RightNeed) =>
    [
      `${n.operation} ${t('kr.need.on')} ${n.resource}${n.name && n.name !== '*' ? ` ${n.name}` : n.resource === 'Cluster' ? '' : ' *'} : ${t(`kr.need.${n.state}` as 'kr.need.granted')}`,
      n.state === 'partial' && n.of ? t('kr.need.partial.of', { have: n.have ?? 0, of: n.of }) : '',
      n.evidence ? tk(`kr.need.evidence.${n.evidence}`) : '',
      n.state === 'unknown' ? t('kr.need.unknown.why') : '',
    ]
      .filter(Boolean)
      .join('\n');
  async function copy(line: string) {
    if (await copyText(line)) {
      copied = line;
      setTimeout(() => (copied = ''), 2000);
    }
  }
  // What lacks, said on the card: the rights that are missing or held in part (degraded, closed), or those that cannot be established (unknown).
  const lacking = $derived(fn.needs.filter((n) => n.state === 'missing' || n.state === 'partial').map(label).join(', '));
  const undecided = $derived(fn.needs.filter((n) => n.state === 'unknown').map(label).join(', '));
</script>

<article class="fc {fn.state}" data-testid={`rights-fn-${fn.id}`} data-state={fn.state}>
  <div class="fh">
    {#if functionPicto[fn.id]}<CurveIcon name={functionPicto[fn.id]} size={20} testid={`rights-picto-${fn.id}`} />{/if}
    <b>{tk(`kr.fn.${fn.id}`)}</b>
    <span class="spacer"></span>
    <span class="st {fn.state}" data-testid={`rights-state-${fn.id}`}>{tk(`kr.state.${fn.state}`)}</span>
  </div>
  {#if fn.needs.length}
    <div class="rt">
      {#each fn.needs as n, i (i)}
        <span class="rg {n.state}" data-testid={`rights-need-${fn.id}-${n.operation}-${n.resource}`} data-state={n.state} use:tip={bubble(n)}>
          <b>{label(n)}</b>{#if suffix(n)}<span class="o">{suffix(n)}</span>{/if}
        </span>
      {/each}
    </div>
  {:else}
    <p class="muted small">{fn.group === 'service' ? t('kr.service.note') : t('kr.none')}</p>
  {/if}
  {#if fn.state === 'shut'}
    <p class="muted small" data-testid={`rights-shut-${fn.id}`}>{t('kr.gestures.closed')}</p>
  {:else if lacking && (fn.state === 'degraded' || fn.state === 'closed')}
    <p class="small lack" data-testid={`rights-lack-${fn.id}`}>{t(`kr.card.lacks.${fn.state}` as 'kr.card.lacks.closed', { needs: lacking })}</p>
  {:else if fn.state === 'unknown' && undecided}
    <p class="muted small" data-testid={`rights-lack-${fn.id}`}>{t('kr.card.lacks.unknown', { needs: undecided })}</p>
  {/if}
  <p class="muted small" data-testid={`rights-effect-${fn.id}`}>{tk(`kr.eff.${fn.id}`)}</p>
  {#if fn.copy?.length}
    <div class="acls" data-testid={`rights-acl-${fn.id}`}>
      {#each fn.copy as line (line)}
        <div class="acl">
          <code>{line}</code>
          <button type="button" onclick={() => copy(line)}>{copied === line ? t('kr.copied') : t('kr.copy')}</button>
        </div>
      {/each}
    </div>
  {/if}
</article>

<style>
  .fc {
    --c: var(--ok);
    display: grid;
    gap: var(--s1);
    align-content: start;
    padding: var(--s2) var(--s3) var(--s2);
    border: 1px solid var(--border);
    border-top: 3px solid var(--c);
    border-radius: var(--r2);
    background: var(--panel);
    min-width: 0;
  }
  .fc.degraded {
    --c: var(--warn);
  }
  .fc.closed {
    --c: var(--bad);
  }
  .fc.unknown,
  .fc.off,
  .fc.shut {
    --c: var(--muted);
    border-top-style: dashed;
  }
  .fh {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .fh b {
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .spacer {
    flex: 1;
  }
  .st {
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
    color: var(--muted);
  }
  .st.complete {
    color: var(--ok-ink, var(--text));
  }
  .st.degraded {
    color: var(--warn-ink);
  }
  .st.closed {
    color: var(--bad-ink);
  }
  .lack {
    margin: 0;
    color: var(--text);
  }
  .rt {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .rg {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--ok) 40%, var(--border));
    background: color-mix(in srgb, var(--ok) 8%, var(--surface));
    font-size: var(--t1);
    white-space: nowrap;
  }
  .rg b {
    font-family: var(--mono);
    font-size: var(--t1);
    font-weight: 600;
  }
  .rg .o {
    color: var(--muted);
    font-size: var(--t1);
  }
  .rg.missing {
    border-color: color-mix(in srgb, var(--bad) 55%, var(--border));
    background: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .rg.partial {
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
    background: color-mix(in srgb, var(--warn) 12%, var(--surface));
  }
  .rg.unknown {
    border-style: dashed;
    background: transparent;
    color: var(--muted);
  }
  .acls {
    display: grid;
    gap: var(--s1);
  }
  .acl {
    display: flex;
    gap: var(--s2);
    align-items: center;
    justify-content: space-between;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--well);
    border: 1px solid var(--tile-border);
    font-family: var(--mono);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .acl code {
    min-width: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .acl button {
    flex: none;
    font-size: var(--t1);
    padding: 0 var(--s2);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
