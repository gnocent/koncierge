<script lang="ts">
  // The two dates of Before and after: ready choices, and a free date to the second. They live in the address.
  import Blocks, { type Choice } from '../../components/Blocks.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { local, localMoment, offsetText } from '../../lib/localDate';
  import { router } from '../../lib/router.svelte';

  let {
    from,
    to,
    atNow,
    skipped = $bindable(null),
  }: {
    from: number;
    to: number;
    /** The second date is the present. */
    atNow: boolean;
    /** The field whose hour the clock skips. */
    skipped?: 'from' | 'to' | null;
  } = $props();

  const HOUR = 3_600_000;
  // « Before » is counted back from the second date, « after » from now.
  const BEFORE = { '1h': HOUR, '6h': 6 * HOUR, day: 24 * HOUR, '7d': 168 * HOUR, '14d': 336 * HOUR } as const;
  const AFTER = { '1h': HOUR, day: 24 * HOUR } as const;
  type BeforeKey = keyof typeof BEFORE;
  type AfterKey = 'now' | keyof typeof AFTER;
  const beforeChoices: Choice<BeforeKey>[] = (Object.keys(BEFORE) as BeforeKey[]).map((k) => ({ value: k, text: t(k === '14d' ? 'comparep.preset.14d' : (`compare.preset.${k}` as Key)) }));
  const afterChoices: Choice<AfterKey>[] = (['now', '1h', 'day'] as const).map((k) => ({ value: k, text: t(`compare.preset.${k}` as Key) }));
  const beforeNow = $derived((Object.keys(BEFORE) as BeforeKey[]).find((k) => from === to - BEFORE[k]) ?? null);
  const afterNow = $derived<AfterKey | null>(atNow ? 'now' : null);

  const FROM = { name: 'from', label: 'compare.free.from', testid: 'compare-from', zoneTestid: 'compare-from-zone' } as const;
  const TO = { name: 'to', label: 'compare.free.to', testid: 'compare-to', zoneTestid: 'compare-to-zone' } as const;

  // An hour the clock skips is refused: the date stays, and the field says so.
  const pick = (name: 'from' | 'to', value: string) => {
    const when = localMoment(value);
    skipped = when.gap ? name : skipped === name ? null : skipped;
    if (Number.isFinite(when.ms)) router.set({ [name]: when.ms });
  };
</script>

{#snippet free(f: typeof FROM | typeof TO, ms: number)}
  <label>
    <span class="sr">{t(f.label)}</span>
    <input type="datetime-local" step="1" value={local(ms)} onchange={(e) => pick(f.name, e.currentTarget.value)} aria-invalid={skipped === f.name} title={skipped === f.name ? t('action.reset.gap') : undefined} data-testid={f.testid} />
    <span class="clock" data-testid={f.zoneTestid}>{offsetText(ms)}</span>
  </label>
{/snippet}

<section class="panel dates" data-testid="compare-dates">
  <div class="side">
    <span class="which">{t('compare.before')}</span>
    <Blocks bare label={t('compare.before')} name="compare-before" choices={beforeChoices} value={beforeNow} onchange={(k) => router.set({ from: to - BEFORE[k] })} />
    {@render free(FROM, from)}
  </div>
  <div class="side">
    <span class="which">{t('compare.after')}</span>
    <Blocks bare label={t('compare.after')} name="compare-after" choices={afterChoices} value={afterNow} onchange={(k) => router.set({ at: null, to: k === 'now' ? null : Date.now() - AFTER[k] })} />
    {@render free(TO, to)}
  </div>
</section>
{#if skipped}<p class="note" role="alert" data-testid="compare-gap">{t('action.reset.gap')}</p>{/if}

<style>
  .dates {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    margin-bottom: var(--s2);
  }
  .side {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
  }
  .which {
    width: 3.5rem;
    font-size: var(--t2);
    color: var(--muted);
  }
  label {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  input {
    font-size: var(--t1);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .clock {
    color: var(--muted);
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--warn-ink);
  }
</style>
