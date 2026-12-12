<script lang="ts">
  // What an answer of the chronicle says about itself, said where it is read (v33, lot D4a): what may still arrive, what the reader does not see,
  // what was cut, the neighbours left out and those of today. Without it, « nothing seen » would be read as « nothing happened ».
  import type { ChronicleAnswer } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t } from '../lib/i18n';

  let { answer, prefix }: { answer: ChronicleAnswer | null | undefined; prefix: string } = $props();
</script>

{#if answer}
  {#if answer.pending}<p class="muted small" role="status" data-testid={`${prefix}-pending`}>{t('act.pending')}</p>{/if}
  {#if !answer.gestures}<p class="muted small" role="status" data-testid={`${prefix}-nogestures`}><b>{t('marks.noGestures.title')}</b> · {t('marks.noGestures.body')}</p>{/if}
  {#if answer.partial}<p class="muted small" role="status" data-testid={`${prefix}-cut`}>{t('marks.partial.title')}</p>{/if}
  {#if answer.near_today}<p class="muted small" role="status" data-testid={`${prefix}-neartoday`}>{t('act.nearToday', { at: dateTime(answer.near_at ?? 0) })}</p>{/if}
  {#if answer.near_more}<p class="muted small" data-testid={`${prefix}-nearmore`}>{t('act.nearMore', { n: answer.near_more })}</p>{/if}
{/if}

<style>
  p {
    margin: 0;
  }
  .small {
    font-size: 0.8rem;
  }
</style>
