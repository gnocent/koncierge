<script lang="ts">
  // A SCRAM account: its creation or the change of its password for a mechanism,
  // and the removal of one of its credentials. The password is made by Koncierge
  // and shown once by whoever opened this form, or typed here, in which case it
  // goes in the body of the execution only: the preview never sees it. Kafka
  // gives no secret back, so there is nothing else to show.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionResult } from '../lib/api';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import StepSlider from './StepSlider.svelte';

  const MECHANISMS = ['SCRAM-SHA-512', 'SCRAM-SHA-256'] as const;
  // 4096 is the least Kafka takes, 16384 the most; 8192 is proposed.
  const ITERATIONS = [4096, 8192, 12288, 16384];

  let {
    cluster,
    user,
    mechanisms = [],
    remove = false,
    onclose,
    ondone,
  }: {
    cluster: string;
    /** The account to change or to remove; to create, it is typed. */
    user?: string;
    /** The credentials it has: the one proposed first, the ones that can be removed. */
    mechanisms?: string[];
    /** Removes a credential in place of setting one. */
    remove?: boolean;
    onclose: () => void;
    /** Called with what the cluster gave back: the password made for the account, when it was. */
    ondone?: (result?: ActionResult) => void;
  } = $props();

  let typedName = $state('');
  let mechanism = $state<string>(untrack(() => mechanisms[0] ?? 'SCRAM-SHA-512'));
  let iterations = $state<number | null>(8192);
  let how = $state<'made' | 'typed'>('made');
  let password = $state('');

  const name = $derived(user ?? typedName.trim());
  const creating = $derived(user === undefined);
  const choices = $derived<Choice<string>[]>(
    (remove ? mechanisms : [...MECHANISMS]).map((m) => ({ value: m, text: m, tag: mechanisms.includes(m) && !remove ? t('scram.has') : undefined })),
  );
  const hows = $derived<Choice<'made' | 'typed'>[]>([
    { value: 'made', text: t('scram.password.made') },
    { value: 'typed', text: t('scram.password.typed') },
  ]);

  const request = $derived.by((): ActionBody | null => {
    if (!name) return null;
    if (remove) return { kind: 'scram.delete', user: name, mechanism };
    if (iterations === null || (how === 'typed' && !password)) return null;
    return { kind: 'scram.upsert', user: name, mechanism, iterations };
  });
  // Typed, the password comes with the execution only.
  const atRun = $derived(!remove && how === 'typed' ? { password } : undefined);
  const title = $derived(remove ? t('scram.title.delete', { user: name }) : creating ? t('scram.title.create') : t('scram.title.change', { user: name }));
  const help = $derived(remove ? t('scram.help.delete') : creating ? t('scram.help.create') : t('scram.help.change'));
  const label = $derived(remove ? t('scram.confirm.delete') : creating ? t('scram.confirm.create') : t('scram.confirm.change'));
</script>

<ActionPanel {cluster} {title} {help} {request} {label} {atRun} {onclose} {ondone}>
  {#if creating}
    <label class="grow">{t('scram.user')}<input type="text" autocomplete="off" spellcheck="false" bind:value={typedName} data-testid="scram-user" /></label>
  {/if}
  <Blocks label={t('scram.mechanism')} {choices} value={mechanism} onchange={(v) => (mechanism = v)} name="scram-mechanism" />
  {#if !remove}
    <StepSlider
      label={t('scram.iterations')}
      marks={ITERATIONS}
      value={iterations}
      onchange={(v) => (iterations = v)}
      words={(v) => t('scram.iterations.words', { n: num(v) })}
      impossible={(v) => v < 4096 || v > 16384}
      why={() => t('scram.iterations.range')}
      exact={{}}
      name="scram-iterations"
    />
    <Blocks label={t('scram.password')} choices={hows} value={how} onchange={(v) => (how = v)} name="scram-password-how" />
    {#if how === 'typed'}
      <label class="grow">{t('scram.password.label')}<input type="password" autocomplete="new-password" spellcheck="false" bind:value={password} data-testid="scram-password" /></label>
    {/if}
  {/if}
</ActionPanel>
