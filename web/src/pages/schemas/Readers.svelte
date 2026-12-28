<script lang="ts">
  // Beside the two versions: what each direction reads of what the other wrote, then in which order to move to the newer one, or who
  // would be concerned when the subject has no topic. Only Avro is judged; the other formats are asked of the registry.
  import type { SchemaDiffOut, SchemaUsage } from '../../lib/api/schemas';
  import { rate } from '../../lib/format';
  import { count, span } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { pictos, type Picto } from '../../lib/pictos';
  import { causeWords, held, keptFor, topicOf } from './fields';
  import { orderOfLevel } from './todo';

  let { subject, diff, level, own, usage, ontest }: {
    subject: string;
    diff: SchemaDiffOut;
    level: string;
    /** The level is set on this subject, not inherited. */
    own: boolean;
    usage?: SchemaUsage;
    ontest: () => void;
  } = $props();

  const words = { t, tn };
  const SHOWN = 3, NAMED = 2;
  const none = $derived(level === 'NONE');
  const v = $derived(diff.verdict);
  const judged = $derived(diff.judged && v?.backward !== undefined && v.forward !== undefined);
  const holds = $derived(judged && held(level).every((side) => v![side]));

  const directions = $derived(
    (['backward', 'forward'] as const).map((side) => {
      const causes = (diff.fields ?? []).flatMap((r) => (r.why ?? []).filter((w) => w.startsWith(`${side}:`)).map((w) => causeWords(r, w, words)));
      causes.push(...(diff.general ?? []).filter((w) => w.startsWith(`${side}:`)).map((w) => tk(`sreg.diff.why.${w.slice(side.length + 1)}`, {}, t('sch.why.other'))));
      const ok = !!v?.[side];
      const asked = !none && held(level).includes(side);
      return {
        side, ok, causes,
        // Written `testid: '…'`, the form the guard of the identifiers reads.
        ...(side === 'backward' ? { testid: 'schema-level-backward' } : { testid: 'schema-level-forward' }),
        hard: !ok && held(level).includes(side),
        written: side === 'backward' ? diff.from : diff.to,
        read: side === 'backward' ? diff.to : diff.from,
        asked: none ? t('sch.readers.noLevel') : !asked ? t('sch.readers.notAsked') : t(own ? 'sch.readers.own' : 'sch.readers.global'),
      };
    }),
  );

  const order = $derived(diff.order ?? orderOfLevel(level));
  const topics = $derived(usage?.topics ?? []);
  const groups = $derived([...new Set(topics.flatMap((x) => x.readers.map((r) => r.group)))]);
  const kept = $derived(keptFor(topics));
  const speed = $derived(topics.some((x) => x.rate !== undefined) ? topics.reduce((a, x) => a + (x.rate ?? 0), 0) : undefined);

  interface Step { id: 'readers' | 'producers'; picto: Picto; name: string; lines: { text: string; warn?: boolean }[] }
  const steps = $derived.by<Step[]>(() => {
    const later = order === 'producers_first';
    const names = groups.slice(0, NAMED).map((text) => ({ text }));
    if (groups.length > NAMED) names.push({ text: tn('sch.readers.more', groups.length - NAMED, { n: count(groups.length - NAMED) }) });
    // Read after the producers have moved, the older messages are still there as long as the topic keeps them.
    const wait = !later ? [] : !kept ? (topics.length ? [{ text: t('sch.order.keptUnread', { v: diff.from }), warn: true }] : []) : [{ text: kept.forever ? t('sch.order.stay', { v: diff.from }) : t('sch.order.after', { time: span(kept.ms / 1000), v: diff.from }), warn: true }];
    const readers: Step = { id: 'readers', picto: 'people', name: groups.length ? tn('sch.top.groups', groups.length, { n: count(groups.length) }) : t('sreg.usage.noGroup'), lines: [...wait, ...names] };
    const written = [speed === undefined ? '' : t('sch.order.rate', { rate: rate(speed) }), later && kept && !kept.forever ? t('sch.order.kept', { time: span(kept.ms / 1000) }) : ''].filter(Boolean).join(', ');
    const producers: Step = { id: 'producers', picto: 'controller', name: topics.length > 1 ? t('sch.order.producersMany') : t('sch.order.producers', { topic: topics[0]?.name ?? '' }), lines: written ? [{ text: written }] : [] };
    return later ? [producers, readers] : [readers, producers];
  });
  const ordered = $derived(order === 'consumers_first' || order === 'producers_first');
</script>

{#snippet picture(p: Picto)}
  <svg class="pic" width="18" height="18" viewBox="0 0 24 24" aria-hidden="true">{@html pictos[p]}</svg>
{/snippet}

{#if diff.comparable}
  <div class="readers">
    {#if judged}
      <section data-testid="schema-verdict" data-holds={none ? 'none' : holds}>
        <h3>{t('sch.readers.title')}</h3>
        {#each directions as d (d.side)}
          <div class="box" class:hard={d.hard} class:ok={d.ok} class:no={!d.ok} data-testid={d.testid}>
            <div class="way">
              {@render picture('messages')}<b>{d.written ? t('sch.readers.messages', { v: d.written }) : t('sch.test.messagesYours')}</b>
              <span class="arrow"></span>
              {@render picture('people')}<b>{d.read ? t('sch.readers.reader', { v: d.read }) : t('sch.test.readerYours')}</b>
              <span class="mark" role="img" aria-label={t(d.ok ? 'frame.mark.ok' : 'frame.mark.bad')}>{d.ok ? '✓' : '✗'}</span>
            </div>
            <p class="sub">{d.side.toUpperCase()}, {d.asked}</p>
            {#each d.causes.slice(0, SHOWN) as cause, i (i)}<p class="cause">{cause}</p>{/each}
            {#if d.causes.length > SHOWN}<p class="sub">{tn('sch.readers.more', d.causes.length - SHOWN, { n: count(d.causes.length - SHOWN) })}</p>{/if}
          </div>
        {/each}
        <p class="sub flat">{t(none ? 'sreg.diff.verdict.none' : holds ? 'sreg.diff.verdict.ok' : 'sreg.diff.verdict.bad', { level })}</p>
        {#if v?.partial}<p class="sub flat">{t('sreg.diff.partial')}</p>{/if}
        <button type="button" class="act sm" onclick={ontest} data-testid="schema-verdict-test">{t('sreg.diff.test')}</button>
      </section>
    {:else}
      <section data-testid="schema-verdict-asked">
        <p>{t(diff.unjudged === 'reference' ? 'sreg.diff.partial' : 'sreg.diff.asked')}</p>
        <p class="sub flat" data-testid="schema-level-unjudged">{t('sreg.diff.unjudged')}</p>
        <button type="button" class="act sm" onclick={ontest} data-testid="schema-verdict-test">{t('sreg.diff.test')}</button>
      </section>
    {/if}

    {#if usage?.no_topic}
      <section>
        <h3>{t('sch.who.title')}</h3>
        <div class="box lone" class:absent={usage.no_topic === 'topic_absent'}>
          {@render picture('cylinder')}
          {#if usage.no_topic === 'topic_absent'}
            <span><b>{t('sch.who.topic', { topic: topicOf(subject) })}</b><span class="warn">{t('sch.who.absent')}</span></span>
          {:else}
            <span>{t(usage.no_topic === 'record_name' ? 'sch.noTopic.byName' : 'sch.noTopic.unread')}</span>
          {/if}
        </div>
      </section>
    {:else if topics.length && order && diff.to}
      <section data-order={order}>
        <h3>{t(order === 'any' ? 'sch.order.titleAny' : 'sch.order.title', { v: diff.to })}</h3>
        {#if order === 'none'}
          <p>{t('sch.todo.noOrder')}</p>
        {:else}
          {#each steps as s, i (s.id)}
            {#if i && ordered}<span class="down" aria-hidden="true"></span>{/if}
            <div class="box step">
              {#if ordered}<span class="num" class:first={!i}>{i + 1}</span>{/if}
              {@render picture(s.picto)}
              <span><b>{s.name}</b>{#each s.lines as line, k (k)}<span class:warn={line.warn} class:sub={!line.warn}>{line.text}</span>{/each}</span>
            </div>
          {/each}
        {/if}
        {#if !diff.order}<p class="sub flat">{t('sch.todo.fromLevel')}</p>{/if}
      </section>
    {/if}
  </div>
{/if}

<style>
  .readers {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    padding-bottom: var(--s1);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
    font-weight: 600;
  }
  p {
    margin: 0;
  }
  .box {
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .box.hard {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .way {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .way b {
    white-space: nowrap;
  }
  .arrow {
    position: relative;
    flex: 1;
    min-width: var(--s4);
    border-top: 2px dashed var(--muted);
  }
  .arrow::after {
    content: '';
    position: absolute;
    top: -5px;
    right: 0;
    width: 6px;
    height: 6px;
    border-top: 2px solid var(--muted);
    border-right: 2px solid var(--muted);
    transform: rotate(45deg);
  }
  .ok .arrow,
  .ok .arrow::after {
    border-color: var(--series-2);
    border-top-style: solid;
  }
  .hard .arrow,
  .hard .arrow::after {
    border-color: var(--bad);
  }
  .mark {
    flex: none;
    box-sizing: border-box;
    width: 20px;
    height: 20px;
    border: 1.5px solid var(--muted);
    border-radius: 50%;
    color: var(--muted);
    font-weight: 700;
    line-height: 17px;
    text-align: center;
  }
  .ok .mark {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    color: var(--ok-ink);
  }
  .hard .mark {
    border-color: var(--bad);
    background: var(--surface);
    color: var(--bad-ink);
  }
  .way ~ p {
    padding-left: var(--s5);
  }
  .sub {
    color: var(--muted);
  }
  .hard .cause {
    color: var(--bad-ink);
  }
  .lone,
  .step {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
  }
  .lone {
    align-items: center;
    padding-block: var(--s3);
  }
  .absent {
    border: 1.5px dashed var(--warn);
  }
  .lone span span,
  .step span span {
    display: block;
  }
  .lone > span,
  .step > span:last-child {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .lone b,
  .step b {
    display: block;
  }
  .warn {
    color: var(--warn-ink);
  }
  .num {
    flex: none;
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background: var(--surface-2);
    font-weight: 600;
    line-height: 22px;
    text-align: center;
  }
  .num.first {
    background: var(--accent);
    color: var(--surface);
  }
  .down {
    position: relative;
    height: var(--s3);
    margin: calc(-1 * var(--s2)) 0;
    margin-left: var(--s5);
    border-left: 2px solid var(--accent);
    width: 0;
  }
  .down::after {
    content: '';
    position: absolute;
    bottom: 0;
    left: -5px;
    width: 6px;
    height: 6px;
    border-right: 2px solid var(--accent);
    border-bottom: 2px solid var(--accent);
    transform: rotate(45deg);
  }
  .pic {
    flex: none;
  }
  button {
    align-self: flex-start;
  }
</style>
