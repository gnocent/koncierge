<script lang="ts">
  // What did not arrive: its way step by step, the tries, and the text that waits.
  import { messageTitle, type Failure } from './failure.ts';
  import { timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';

  /** `text`: the words of the mail that did not leave, once read. */
  let { failure: f, name, webhook, text }: { failure: Failure; name: string; webhook: boolean; text?: string } = $props();
  const paper = $derived.by(() => {
    const body = f.mail ? text : f.text;
    if (!body) return undefined;
    const title = f.mail ? f.mail.subject : f.alert?.title;
    // The text of a sheet opens on its title: written once, in bold.
    return { title, text: title && body.startsWith(title) ? body.slice(title.length).trimStart() : body };
  });

  const say = (k: string, v?: Record<string, string>) => t(k as Key, v);

  type Step = { title: string; said: string };
  const why = $derived(t(`mlb.why.${f.refused ? 'address' : f.reason}`));
  const steps = $derived.by((): Step[] => {
    const alert = !f.mail && !f.message;
    const all: Step[] = [
      { title: t(f.message ? `mlb.fail.${f.message.kind}` : alert ? 'mlb.fail.alert' : 'mlb.fail.written'), said: f.mail ? t('mlb.fail.by', { author: f.mail.author }) : f.since ? timeOfDay(f.since) : '' },
      { title: t(webhook ? 'mlb.fail.webhook' : 'mlb.fail.relay'), said: t(f.steps[1] === 'ok' ? 'mlb.fail.joined' : f.steps[1] === 'bad' ? 'mlb.fail.notJoined' : 'mlb.fail.unknown') },
      { title: t('mlb.fail.accepted'), said: t(f.steps[2] === 'ok' ? 'mlb.fail.yes' : f.steps[1] === 'unknown' ? 'mlb.fail.unknown' : 'mlb.fail.never') },
      { title: name, said: t('mlb.fail.nothing') },
    ];
    return all.map((s, k) => (f.steps[k] === 'bad' ? { ...s, said: why } : s));
  });
  const shown = $derived(f.tries === undefined ? 0 : (f.max ?? 30));
</script>

<section class="fail" data-testid="mails-failure">
  <div class="main">
    <header>
      <b>{f.relay ? tn('mlb.fail.relayTitle', f.relay) : name}</b>
      {#if f.since}<b class="bad">{f.mail ? t('mlb.fail.notLeft', { at: timeOfDay(f.since) }) : t('mlb.fail.since', { at: timeOfDay(f.since) })}</b>{/if}
    </header>
    {#if f.mail && !paper}<p>{f.mail.subject}</p>{/if}
    {#if f.message}<p><b data-testid="mails-failure-message">{messageTitle(f.message, say)}</b></p>{/if}
    <ol>
      {#each steps as s, k (k)}
        <li class={f.steps[k]}><b>{s.title}</b><span>{s.said}</span></li>
      {/each}
    </ol>
    <p class="bad">{f.refused ? t('mlb.fail.refused', { address: f.refused.address, code: String(f.refused.code) }) : t(`al.reason.${f.reason}`)}</p>
    {#if shown}
      <div class="tries" aria-hidden="true">{#each { length: shown } as _, k (k)}<i class:done={k < f.tries!}></i>{/each}</div>
      <p data-testid="mails-failure-tries">
        {tn('mlb.fail.tries', f.tries!, { max: String(shown) })}{#if f.next}, {t('mlb.fail.next', { at: timeOfDay(f.next) })}{/if}{#if f.waiting > 1}, {tn('mlb.fail.waiting', f.waiting)}{/if}
      </p>
    {:else if f.givenUp}
      <p data-testid="mails-failure-tries">{t('mlb.fail.givenUp')}</p>
    {/if}
  </div>
  {#if paper}
    <div class="paper" data-testid="mails-failure-paper">
      {#if paper.title}<b>{paper.title}</b>{/if}
      <pre>{paper.text}</pre>
    </div>
  {/if}
</section>

<style>
  .fail { display: flex; flex-wrap: wrap; gap: var(--s3); margin: 0 var(--s3) var(--s2); padding: var(--s3); border: 1.5px solid var(--bad); border-radius: var(--r2); background: color-mix(in srgb, var(--bad) 5%, var(--surface)); }
  .main { flex: 3 1 24rem; min-width: 0; }
  header { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--s2); margin-bottom: var(--s2); }
  ol { display: flex; flex-wrap: wrap; gap: var(--s2); margin: 0 0 var(--s2); padding: 0; list-style: none; }
  li { flex: 1 1 8rem; min-width: 0; display: flex; flex-direction: column; padding: var(--s2); border: 1px solid var(--border); border-radius: var(--r1); background: var(--surface); font-size: var(--t1); overflow-wrap: anywhere; }
  li.ok b::after { content: ' ✓'; color: var(--ok); }
  li.bad { border: 2px solid var(--bad); }
  li.bad b::after { content: ' ✗'; color: var(--bad); }
  li.bad span { color: var(--bad); font-weight: 600; }
  li.unknown { border-style: dashed; color: var(--muted); }
  p { margin: 0 0 var(--s1); font-size: var(--t1); }
  .bad { color: var(--bad); }
  .tries { display: flex; gap: var(--s1); margin-bottom: var(--s1); }
  .tries i { flex: 1; max-width: 10px; height: 12px; border: 1px solid var(--border); border-radius: var(--r1); background: var(--surface); }
  .tries i.done { border-color: var(--bad); background: color-mix(in srgb, var(--bad) 25%, var(--surface)); }
  .paper { flex: 1 1 14rem; min-width: 0; max-height: 14rem; overflow: auto; padding: var(--s2) var(--s3); border: 1px solid var(--border); border-radius: var(--r1); background: var(--surface); font-size: var(--t1); overflow-wrap: anywhere; }
  pre { margin: 0; white-space: pre-wrap; font-family: inherit; }
</style>
