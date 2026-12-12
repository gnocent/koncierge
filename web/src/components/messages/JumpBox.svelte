<script lang="ts">
  // « Aller à »: one field for where to look. It says what it understood and, at « Lire », fills the form with it (partition, mode,
  // fields, a block of filter) and reads; the address is the form's, and nothing here writes it.
  import { dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { spanText, understand, type Jump } from '../../lib/messages/jump';

  let {
    ids,
    partition,
    disabled = false,
    why = '',
    onjump,
  }: {
    /** The partitions of the topic. */
    ids: number[];
    /** The partition the form has, when it has one. */
    partition: number | undefined;
    /** The person may not read the content: the box is shown, off, with its reason. */
    disabled?: boolean;
    why?: string;
    /** The form takes what was understood and reads it. */
    onjump: (j: Jump) => void;
  } = $props();

  let text = $state('');
  const jump = $derived(understand(text, ids, partition));
  const says = $derived.by(() => {
    switch (jump.kind) {
      case 'around':
        return t('messages.jump.around', { offset: num(jump.offset), p: jump.partition });
      case 'date':
        return t('messages.jump.date', { date: dateTime(jump.ms, true) });
      case 'span':
        return t('messages.jump.span', { span: spanText(jump.span) });
      case 'text':
        return t('messages.jump.text', { text: jump.text });
      default:
        return '';
    }
  });
  /** What is wrong with the text, when it cannot be read as it stands. */
  const problem = $derived(jump.kind === 'ask' ? t('messages.jump.ask', { offset: num(jump.offset) }) : jump.kind === 'bounds' ? t('messages.jump.bounds', { p: jump.partition, min: jump.min, max: jump.max }) : '');
  const go = () => {
    if (!disabled && jump.kind !== 'empty' && !problem) onjump(jump);
  };
</script>

<div class="jump" data-testid="messages-jump">
  <div class="ln" class:off={disabled}>
    <label class="lab" for="messages-jump-input">{t('messages.jump.label')}</label>
    <input
      id="messages-jump-input"
      type="text"
      autocomplete="off"
      {disabled}
      bind:value={text}
      placeholder={t('messages.jump.ph')}
      onkeydown={(e) => e.key === 'Enter' && (e.preventDefault(), go())}
      data-testid="messages-jump-input"
    />
    <button type="button" class="read" disabled={disabled || jump.kind === 'empty' || !!problem} onclick={go} data-testid="messages-jump-read">{t('messages.read')}</button>
  </div>
  {#if disabled}
    <p class="muted small" data-testid="messages-jump-why">{why}</p>
  {:else if problem}
    <p class="small bad" data-testid="messages-jump-problem">{problem}</p>
  {:else if says}
    <p class="small" data-testid="messages-jump-says">{t('messages.jump.says')} <b>{says}</b></p>
  {/if}
</div>

<style>
  .jump {    display: grid;    gap: var(--s1);  }
  .ln {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s2);  }
  .lab {    font-size: var(--t1);    font-weight: 600;    color: var(--text);  }
  input {    flex: 1 1 8rem;    min-width: 0;    font-size: var(--t1);    padding-block: var(--s1);  }
  .read {    font-weight: 500;    padding-block: var(--s1);  }
  .small {    margin: 0;    font-size: var(--t1);  }
  .bad {    color: var(--warn, var(--text));  }
</style>
