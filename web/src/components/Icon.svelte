<script lang="ts" module>
  // Line icons drawn for this application (24 × 24 grid, stroke only): no
  // icon font and no package, the binary must stay self-contained.
  const shapes: Record<string, string> = {
    home: '<rect x="3" y="3" width="7.5" height="7.5" rx="1.5"/><rect x="13.5" y="3" width="7.5" height="7.5" rx="1.5"/><rect x="3" y="13.5" width="7.5" height="7.5" rx="1.5"/><rect x="13.5" y="13.5" width="7.5" height="7.5" rx="1.5"/>',
    topology:
      '<circle cx="12" cy="5" r="2.5"/><circle cx="5" cy="19" r="2.5"/><circle cx="19" cy="19" r="2.5"/><path d="M12 7.5V12M12 12l-5.3 5.2M12 12l5.3 5.2"/>',
    flows: '<path d="M3 7h3c6 0 6 10 12 10h3M3 17h3c6 0 6-10 12-10h3M18.5 4.5 21 7l-2.5 2.5M18.5 14.5 21 17l-2.5 2.5"/>',
    events: '<path d="M8.5 6H21M8.5 12H21M8.5 18H21M3.5 6h.1M3.5 12h.1M3.5 18h.1"/>',
    losses: '<path d="M12 3.5 2.5 20h19L12 3.5z"/><path d="M12 10v4.5M12 17.2v.1"/>',
    rack: '<rect x="5" y="2.5" width="14" height="19" rx="1.5"/><path d="M5 8h14M5 13.5h14M5 19h14M8 5.3h.1M8 10.8h.1M8 16.3h.1M11 5.3h5M11 10.8h5M11 16.3h5"/>',
    machine:
      '<rect x="3" y="4" width="18" height="7" rx="1.5"/><rect x="3" y="13" width="18" height="7" rx="1.5"/><path d="M7 7.5h.1M7 16.5h.1M11 7.5h6M11 16.5h6"/>',
    node: '<rect x="6.5" y="6.5" width="11" height="11" rx="2"/><path d="M10 3.5v3M14 3.5v3M10 17.5v3M14 17.5v3M3.5 10h3M3.5 14h3M17.5 10h3M17.5 14h3"/>',
    topic:
      '<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>',
    family: '<path d="M3 7a1.5 1.5 0 0 1 1.5-1.5H9l2 2.5h8.5A1.5 1.5 0 0 1 21 9.5v8A1.5 1.5 0 0 1 19.5 19h-15A1.5 1.5 0 0 1 3 17.5V7z"/>',
    path: '<circle cx="5" cy="18" r="2"/><circle cx="19" cy="6" r="2"/><path d="M7 18h8.5a3 3 0 0 0 0-6h-7a3 3 0 0 1 0-6H17"/>',
    users:
      '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c0-3.5 2.9-6 6.5-6s6.5 2.5 6.5 6M16 4.7a3.5 3.5 0 0 1 0 6.6M18 14.5c2.2.8 3.5 2.9 3.5 5.5"/>',
    user: '<circle cx="12" cy="8" r="3.5"/><path d="M5 20c0-3.6 3.1-6 7-6s7 2.4 7 6"/>',
    plug: '<path d="M9 3v5M15 3v5M6.5 8h11v3.5a5.5 5.5 0 0 1-11 0V8zM12 17v4"/>',
    schema: '<path d="M6.5 3.5h7.5l4.5 4.5v11.5a1.5 1.5 0 0 1-1.5 1.5h-10.5a1.5 1.5 0 0 1-1.5-1.5v-14.5a1.5 1.5 0 0 1 1.5-1.5z"/><path d="M14 3.5V8h4.5M9 12.5h6M9 16h6"/>',
    shield:'<path d="M12 3 4.5 6v6c0 4.5 3.2 8 7.5 9 4.3-1 7.5-4.5 7.5-9V6L12 3z"/><path d="M9 12l2.2 2.2L15 10.2"/>',
    crown: '<path d="M4 18h16M4.5 15 3 7l5 3.5L12 5l4 5.5L21 7l-1.5 8z"/>',
    balance: '<path d="M12 4v16M7.5 20h9M5 7h14M5 7l-2.8 6.2a2.9 2.9 0 0 0 5.6 0L5 7zM19 7l-2.8 6.2a2.9 2.9 0 0 0 5.6 0L19 7z"/>',
    zoomout: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="M15.5 15.5 20.5 20.5M7.5 10.5h6"/>',
    plus: '<circle cx="12" cy="12" r="9"/><path d="M12 8v8M8 12h8"/>',
    check: '<circle cx="12" cy="12" r="9"/><path d="M8 12.3l2.7 2.7L16 9.5"/>',
    cross: '<circle cx="12" cy="12" r="9"/><path d="M9 9l6 6M15 9l-6 6"/>',
    bolt: '<path d="M13 3 5 13.5h6L10 21l9-11h-6.5L13 3z"/>',
    play: '<path d="M7 4.5v15l12.5-7.5L7 4.5z"/>',
    pause: '<path d="M8 5v14M16 5v14"/>',
    stop: '<rect x="6" y="6" width="12" height="12" rx="1.5"/>',
    chevron: '<path d="M9 6l6 6-6 6"/>',
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5.5M12 7.6v.1"/>',
    search: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="M15.5 15.5 20.5 20.5"/>',
    copy: '<rect x="8.5" y="8.5" width="12" height="12" rx="2"/><path d="M15.5 8.5V5.5a2 2 0 0 0-2-2h-8a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h3"/>',
    list: '<path d="M8.5 6H21M8.5 12H21M8.5 18H21M3.5 6h.1M3.5 12h.1M3.5 18h.1"/>',
    trash: '<path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 13h9l1-13M10 11v5.5M14 11v5.5"/>',
    pencil: '<path d="M4 20l1-4.5L16.5 4a2 2 0 0 1 3 3L8 18.5 4 20z"/><path d="M14.5 6l3 3"/>',
    replay: '<path d="M20 12a8 8 0 1 1-2.6-5.9"/><path d="M20 4v5h-5"/>',
    undo: '<path d="M8 4.5 3.5 9 8 13.5"/><path d="M3.5 9H14a5.5 5.5 0 0 1 0 11h-3"/>',
    move: '<path d="M3 12h16M14.5 7.5 19 12l-4.5 4.5"/>',
    transfer: '<path d="M3 7.5h15M14.25 3.75 18 7.5l-3.75 3.75M21 16.5H6M9.75 12.75 6 16.5l3.75 3.75"/>',
    lock: '<rect x="5" y="11" width="14" height="9" rx="1.5"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>',
    send: '<path d="M3.5 12 20.5 4l-5 16-3.5-6.5L3.5 12z"/><path d="M12 13.5 20.5 4"/>',
    // An arrow that comes in against a wall, and one that goes out of it.
    in: '<path d="M3 12h12.5M11 7.5l4.5 4.5-4.5 4.5M20 4.5v15"/>',
    out: '<path d="M4 4.5v15M8.5 12H21M16.5 7.5 21 12l-4.5 4.5"/>',
  };

  // Illustrated pictograms in their own colours (the assistant "Add a cluster"): a 32 × 32 grid, filled, no currentColor.
  const pictures: Record<string, string> = {
    adr: '<path d="M16 29s-9-9-9-16a9 9 0 0 1 18 0c0 7-9 16-9 16z" fill="url(#G:or2)"/><circle cx="16" cy="13" r="4" fill="#fff"/>',
    secu: '<path d="M10 14V10a6 6 0 0 1 12 0v4" fill="none" stroke="#8793a6" stroke-width="3"/><rect x="6" y="14" width="20" height="15" rx="3" fill="url(#G:or)"/><circle cx="16" cy="20.5" r="2.4" fill="#8f5508"/><path d="M16 22v3.5" stroke="#8f5508" stroke-width="2"/>',
    droits: '<path d="M16 3l11 4v8c0 7-5 12-11 14C10 27 5 22 5 15V7z" fill="url(#G:vert)"/><path d="M9 16s3-5 7-5 7 5 7 5-3 5-7 5-7-5-7-5z" fill="#fff"/><circle cx="16" cy="16" r="2.4" fill="#1c7a52"/>',
    metr: '<path d="M4 22a12 12 0 0 1 24 0" fill="none" style="stroke:var(--ok)" stroke-width="4" stroke-dasharray="13 40"/><path d="M4 22a12 12 0 0 1 24 0" fill="none" style="stroke:var(--warn)" stroke-width="4" stroke-dasharray="0 14 11 40"/><path d="M4 22a12 12 0 0 1 24 0" fill="none" style="stroke:var(--bad)" stroke-width="4" stroke-dasharray="0 26 12 40"/><path d="M16 22l6-8" stroke="#2a3358" stroke-width="2.5" stroke-linecap="round"/><circle cx="16" cy="22" r="2.5" fill="#2a3358"/>',
    nom: '<path d="M4 6h12l12 12-10 10L6 16z" fill="url(#G:viol)"/><circle cx="10.5" cy="11.5" r="2.5" fill="#fff"/>',
    demo: '<path d="M12 3h8M13.5 3v11L6 25a3 3 0 0 0 2.5 4.5h15A3 3 0 0 0 26 25l-7.5-11V3" fill="#fff" stroke="#2a3358" stroke-width="1.5" stroke-linejoin="round"/><path d="M9.5 20h13l3 5.5a2 2 0 0 1-1.7 3h-15.6a2 2 0 0 1-1.7-3z" fill="url(#G:liq)"/><circle cx="13.5" cy="23.5" r="1.5" fill="#fff" opacity=".8"/><path d="M24 5l1 2.5 2.5 1-2.5 1-1 2.5-1-2.5-2.5-1 2.5-1z" fill="#f5b041"/>',
    kafka: '<path d="M16 7L7 23M16 7l9 16M7 23h18" stroke="#9aa3b2" stroke-width="1.5" fill="none"/><circle cx="16" cy="7" r="4.5" fill="url(#G:bleu)"/><circle cx="7" cy="23" r="4.5" fill="#0ea5c6"/><circle cx="25" cy="23" r="4.5" fill="#8b5cf6"/><circle cx="16" cy="7" r="1.8" fill="#fff"/><circle cx="7" cy="23" r="1.8" fill="#fff"/><circle cx="25" cy="23" r="1.8" fill="#fff"/>',
    lock0: '<path d="M10 14V10a6 6 0 0 1 11-3" fill="none" stroke="#9aa3b2" stroke-width="3"/><rect x="6" y="14" width="20" height="15" rx="3" fill="url(#G:gris)"/>',
    mtls: '<path d="M10 14V10a6 6 0 0 1 12 0v4" fill="none" stroke="#8793a6" stroke-width="3"/><rect x="6" y="14" width="20" height="15" rx="3" fill="url(#G:or)"/><circle cx="16" cy="20.5" r="2.4" fill="#8f5508"/><path d="M16 22v3.5" stroke="#8f5508" stroke-width="2"/><rect x="17" y="2" width="13" height="10" rx="2" fill="#fff" stroke="#4655d4" stroke-width="1.6"/><path d="M19.5 5.5h8M19.5 8.5h5" stroke="#4655d4" stroke-width="1.4"/>',
    sasl: '<circle cx="11" cy="16" r="7" fill="none" stroke="url(#G:or)" stroke-width="3.5"/><path d="M18 16h12M26 16v5M22 16v4" fill="none" stroke="#e59a1c" stroke-width="3.5" stroke-linecap="round"/>',
    topic: '<rect x="4" y="7" width="24" height="5" rx="2" fill="url(#G:bleu)"/><rect x="4" y="14" width="18" height="5" rx="2" fill="#54b3fd"/><rect x="4" y="21" width="21" height="5" rx="2" fill="url(#G:viol)"/>',
    groupe: '<circle cx="11" cy="11" r="5" fill="url(#G:liq)"/><circle cx="22" cy="11" r="5" fill="url(#G:viol)"/><path d="M3 27c0-5 4-8 8-8s8 3 8 8zM14 27c0-5 4-8 8-8s8 3 8 8z" fill="#9fb3d9"/>',
    conf: '<path d="M6 9h20M6 16h20M6 23h20" fill="none" stroke="#9aa3b2" stroke-width="2.5"/><circle cx="12" cy="9" r="3.5" fill="url(#G:or2)"/><circle cx="21" cy="16" r="3.5" fill="url(#G:bleu)"/><circle cx="14" cy="23" r="3.5" fill="url(#G:vert)"/>',
    acl: '<rect x="5" y="5" width="22" height="22" rx="4" fill="url(#G:gris)" stroke="#9aa3b2" stroke-width="2"/><path d="M10 12l3 3 5-6M10 21h12" stroke="#23855c" stroke-width="2.5" fill="none" stroke-linecap="round"/>',
    quota: '<path d="M6 26V14M13 26V8M20 26V17M27 26V11" stroke="#54b3fd" stroke-width="4" stroke-linecap="round"/><path d="M3 10h27" style="stroke:var(--bad)" stroke-width="2" stroke-dasharray="3 2"/>',
    jolo: '<circle cx="16" cy="16" r="12" fill="url(#G:or)"/><path d="M10 16h12M16 10v12" stroke="#fff" stroke-width="3" stroke-linecap="round"/>',
    jmx: '<rect x="4" y="6" width="24" height="18" rx="3" fill="url(#G:bleu)"/><path d="M8 19l4-5 4 3 4-6 4 3" fill="none" stroke="#5fd0a0" stroke-width="2.2" stroke-linecap="round"/><path d="M12 28h8" stroke="#5a6478" stroke-width="3" stroke-linecap="round"/>',
    prod: '<circle cx="16" cy="16" r="12" fill="url(#G:rouge)"/><circle cx="16" cy="16" r="5" fill="#fff"/>',
    preprod: '<circle cx="16" cy="16" r="12" fill="url(#G:or2)"/><circle cx="16" cy="16" r="5" fill="#fff"/>',
    recette: '<circle cx="16" cy="16" r="12" fill="url(#G:or)"/><circle cx="16" cy="16" r="5" fill="#fff"/>',
    dev: '<circle cx="16" cy="16" r="12" fill="url(#G:vert)"/><circle cx="16" cy="16" r="5" fill="#fff"/>',
    tard: '<circle cx="16" cy="16" r="12" fill="#eef1f7" stroke="#9aa3b2" stroke-width="2"/><path d="M16 9v7l5 3" stroke="#5a6478" stroke-width="2.5" fill="none" stroke-linecap="round"/>',
  };

  // Gradients of the pictograms (never a flat fill): the ids carry the instance, so that the picture still draws
  // when the first instance sits in a hidden parent.
  const gradients: Record<string, [string, string, number]> = {
    or: ['#ffd36b', '#e59a1c', 0],
    or2: ['#ff9a52', '#d9480f', 0],
    vert: ['#5fd0a0', '#23855c', 0],
    bleu: ['#6f7cf0', '#3442b8', 0],
    liq: ['#22c3d6', '#8b5cf6', 1],
    viol: ['#d8b4fe', '#9d5ce6', 0],
    gris: ['#eef1f7', '#c3cad6', 0],
    rouge: ['#ff8a8a', '#c22b2b', 0],
  };

  // What each place of the application shows → its shape.
  const alias: Record<string, string> = {
    cluster: 'topology',
    broker: 'node',
    group: 'users',
    produced: 'in',
    read: 'out',
  };
</script>

<script lang="ts">
  let { name, size = 16 }: { name: string; size?: number } = $props();
  const shape = $derived(shapes[alias[name] ?? name]);
  const picture = $derived(name.startsWith('pic-') ? pictures[name.slice(4)] : undefined);
  const uid = $props.id();
  const drawn = $derived(
    picture
      ? Object.entries(gradients).reduce((acc, [k, [a, b, diag]]) => {
          if (!acc.svg.includes(`#G:${k})`)) return acc;
          const defs = `<linearGradient id="${uid}-${k}" x1="0" y1="0" x2="${diag}" y2="1"><stop offset="0" stop-color="${a}"/><stop offset="1" stop-color="${b}"/></linearGradient>`;
          return { svg: acc.svg.replaceAll(`#G:${k})`, `#${uid}-${k})`), defs: acc.defs + defs };
        }, { svg: picture, defs: '' })
      : undefined,
  );
</script>

{#if drawn}<svg class="pic" viewBox="0 0 32 32" width={size} height={size} aria-hidden="true"><defs>{@html drawn.defs}</defs>{@html drawn.svg}</svg>
{:else if shape}<svg viewBox="0 0 24 24" width={size} height={size} aria-hidden="true">{@html shape}</svg>{/if}

<style>
  svg {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
    vertical-align: -0.16em;
    flex: none;
    opacity: 0.85;
  }
  svg.pic {
    stroke: none;
    stroke-width: 1;
    opacity: 1;
  }
</style>
