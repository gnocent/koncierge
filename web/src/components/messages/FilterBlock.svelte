<script lang="ts">
  // One block of the filters: what it looks at, how, and what for. The operators are the ones its « sur quoi » takes, and a value
  // of the wrong type is refused beside the block, which stops « Lire ».
  import { t, type Key } from '../../lib/i18n';
  import { ONS, OPS, fault, isNamed, reop, retarget, takesValue, type Block, type Fault, type On, type Op, type Unit } from '../../lib/messages/where';
  import Blocks, { type Choice } from '../Blocks.svelte';

  let {
    block,
    id,
    legacy,
    prefix,
    onchange,
    onremove,
  }: {
    block: Block;
    /** Names the block for the tests: `messages-fb-and0`. */
    id: string;
    /** The older name of its zones when the block is the first of its kind (`messages-key`, `messages-field`…): the value zone has it, and the name zone has `${legacy}-path` or `${legacy}-name`. */
    legacy?: string;
    /** « Si », « ET » or « OU », said before the block. */
    prefix: string;
    onchange: (b: Block) => void;
    onremove: () => void;
  } = $props();

  // A fault of a block that is still empty is not said before the person has been in it.
  let touched = $state(false);
  const problem = $derived(fault(block));
  const said = $derived(problem && (touched || (problem !== 'name' && problem !== 'value') || (problem === 'name' && !!block.value.trim())) ? problem : undefined);

  const opText = (on: On, op: Op) => t(`messages.fb.op.${op}${on === 'key' && (op === 'eq' || op === 'ne') ? 'F' : ''}` as Key);
  const ons = $derived<Choice<On>[]>(ONS.map((o) => ({ value: o, text: t(`messages.fb.on.${o}` as Key) })));
  const ops = $derived<Choice<Op>[]>(OPS[block.on].map((o) => ({ value: o, text: opText(block.on, o) })));
  const units = $derived<Choice<Unit>[]>((['B', 'KiB', 'MiB'] as const).map((u) => ({ value: u, text: t(`messages.fb.unit.${u}` as Key) })));
  const nameTest = $derived(legacy ? `${legacy}-${block.on === 'field' ? 'path' : 'name'}` : `${id}-name`);
  const placeholder = $derived<Key>(block.op === 'gt' ? 'messages.fb.ph.number' : block.op === 'size_ge' ? 'messages.fb.ph.size' : block.op === 'schema_id' ? 'messages.fb.ph.schema' : 'messages.fb.ph.text');
  const message = (f: Fault) => t(f === 'name' ? (block.on === 'field' ? 'messages.fb.fault.field' : 'messages.fb.fault.header') : (`messages.fb.fault.${f}` as Key), { value: block.value.trim() });
</script>

<div class="block" class:bad={!!said} data-testid={id}>
  <span class="lead">{prefix}</span>
  <div class="how">
    <Blocks bare label={t('messages.fb.on')} name={`${id}-on`} choices={ons} value={block.on} onchange={(o) => onchange(retarget(block, o))} />
    <Blocks bare label={t('messages.fb.op')} name={`${id}-op`} choices={ops} value={block.op} onchange={(o) => onchange(reop(block, o))} />
  </div>
  <div class="zones">
    {#if isNamed(block.on)}
      <input type="text" autocomplete="off" placeholder={t(block.on === 'field' ? 'messages.fb.ph.field' : 'messages.fb.ph.header')} aria-label={t(block.on === 'field' ? 'messages.fb.ph.field' : 'messages.fb.ph.header')} value={block.name} title={block.name || undefined} oninput={(e) => onchange({ ...block, name: e.currentTarget.value })} onblur={() => (touched = true)} data-testid={nameTest} />
    {/if}
    {#if takesValue(block.op)}
      <input type="text" autocomplete="off" placeholder={t(placeholder)} aria-label={t('messages.fb.value')} value={block.value} title={block.value || undefined} oninput={(e) => onchange({ ...block, value: e.currentTarget.value })} onblur={() => (touched = true)} data-testid={legacy ?? `${id}-value`} />
    {/if}
    {#if block.op === 'size_ge'}
      <Blocks bare label={t('messages.fb.unit')} name={`${id}-unit`} choices={units} value={block.unit} onchange={(u) => onchange({ ...block, unit: u })} />
    {/if}
  </div>
  <button type="button" class="x" aria-label={t('messages.fb.remove')} title={t('messages.fb.remove')} onclick={onremove} data-testid={`${id}-remove`}>×</button>
  {#if said}<p class="fault" role="alert" data-testid={`${id}-fault`}>{message(said)}</p>{/if}
</div>

<style>
  .block {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s2);    padding: var(--s1) var(--s2);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--surface);  }
  .block.bad {    border-color: color-mix(in srgb, var(--bad) 55%, var(--border));  }
  .lead {    min-width: 1.8rem;    font-size: var(--t1);    font-weight: 600;    color: var(--muted);  }
  .how {    display: flex;    flex-wrap: wrap;    gap: var(--s1) var(--s2);  }
  .zones {    display: flex;    flex: 1 1 14rem;    flex-wrap: wrap;    gap: var(--s1) var(--s1);    min-width: 0;  }
  .zones input {    flex: 1 1 8rem;    min-width: 0;    font-size: var(--t1);    padding-block: var(--s1);  }
  .x {    padding: 0 var(--s2);    font-size: var(--t2);    line-height: 1.4;  }
  .fault {    flex: 1 1 100%;    margin: 0;    font-size: var(--t1);    color: var(--bad-ink);  }
</style>
