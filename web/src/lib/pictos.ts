// The pictograms of the curves: one small drawing in colours (a hard disk, a processor, a
// stopwatch...) for what each curve measures, to find it among many at a glance and to tell it
// from its neighbours. Drawn by hand on a grid of 24 × 24 for about 20 px, in two to four flat
// colours and an outline; no icon font and no package, the binary must stay self-contained.
//
// The colours say what an object is, never a state: all between sky blue and magenta, away from the
// greens, ambers and reds of the thresholds (--ok, --warn, --bad), which a curve uses for itself.
// The outline (.k), the paper (.w), the ink (.i) and the strokes of an arrow (.a) are tokens of
// app.css, so that the drawings read on both themes; CurveIcon.svelte gives them their style.

const indigo = '#5b63e8';
const indigoDark = '#3a42b0';
const blue = '#4f6ef0';
const blueSoft = '#a8c4fa';
const sky = '#38bdf8';
const skySoft = '#9fdcfa';
const sea = '#2ba3e0';
const navy = '#2d4a9e';
const violet = '#8b5cf6';
const violetSoft = '#c4b5fd';
const fuchsia = '#d946ef';
const fuchsiaSoft = '#f0abfc';
const pink = '#e062b8';
// The ink of the details drawn on the paper (a hand, a contact): dark on both themes, where the outline is light on the dark one.
const ink = '#262e5e';

// A disk seen from above, its platter and its arm. The two that read and write add the arrow of the badge.
const disk = (x: number, y: number, w: number, h: number) => {
  const [cx, cy, r] = [x + w * 0.46, y + h * 0.5, Math.min(w, h) * 0.34];
  const [px, py] = [x + w * 0.83, y + h * 0.2];
  return (
    `<rect class="k" x="${x}" y="${y}" width="${w}" height="${h}" rx="2.4" fill="${indigo}"/>` +
    `<circle class="k w" cx="${cx}" cy="${cy}" r="${r}"/>` +
    `<circle class="k" cx="${cx}" cy="${cy}" r="${r * 0.3}" fill="${indigoDark}"/>` +
    `<path stroke="${ink}" stroke-width="1.5" d="M${px} ${py}L${cx + r * 0.55} ${cy - r * 0.55}"/>` +
    `<circle class="k" cx="${px}" cy="${py}" r="1.2" fill="${indigoDark}"/>`
  );
};

// A round badge at the bottom right with an arrow in it: up, the data goes out; down, it comes in.
const badge = (colour: string, out: boolean) =>
  `<circle class="k" cx="17.2" cy="17.2" r="5.7" fill="${colour}"/>` +
  (out ? '<path class="a" d="M17.2 20.1V14.5M14.8 16.8L17.2 14.4L19.6 16.8"/>' : '<path class="a" d="M17.2 14.3V19.9M14.8 17.6L17.2 20L19.6 17.6"/>');

// The jack of a cable: its housing, the dark cavity and the contacts.
const jack =
  `<rect class="k" x="1.8" y="3" width="15.4" height="12.4" rx="1.8" fill="${sky}"/>` +
  `<rect class="k" x="4.4" y="5.8" width="10.2" height="6.6" rx="0.8" fill="${navy}"/>` +
  [5.5, 7.1, 8.7, 10.3, 11.9, 13.5].map((x) => `<rect class="w" x="${x}" y="6.8" width="0.9" height="3.6"/>`).join('');

export const pictos = {
  // A microphone: its capsule with the grille, the cradle and the foot.
  micro:
    `<path class="k" d="M5.5 11.2v.8a6.5 6.5 0 0 0 13 0v-.8"/><path class="k" d="M12 18.5v2.6M8.4 21.2h7.2"/>` +
    `<defs><linearGradient id="pic-mic" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="${sky}"/><stop offset="0.55" stop-color="${violet}"/><stop offset="1" stop-color="${fuchsia}"/></linearGradient></defs>` +
    `<rect class="k" x="8.6" y="2.6" width="6.8" height="12" rx="3.4" fill="url(#pic-mic)"/>` +
    '<path class="a" stroke-width="0.9" opacity="0.6" d="M8.6 7h6.8M8.6 9.4h6.8M8.6 11.8h6.8"/>' +
    '<path class="a" stroke-width="1.1" opacity="0.75" d="M10.2 4.4v3"/>',
  // The same microphone to stop: a red square, for a recording under way.
  'micro-stop': `<defs><linearGradient id="pic-mic-stop" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fb923c"/><stop offset="0.5" stop-color="#ef4444"/><stop offset="1" stop-color="#be185d"/></linearGradient></defs><rect class="k" x="5" y="5" width="14" height="14" rx="3.2" fill="url(#pic-mic-stop)"/><path class="a" stroke-width="1.1" opacity="0.55" d="M7.4 7.2h9"/>`,
  // A hard disk: its case, its platter and its arm.
  disk: disk(2.5, 3.5, 19, 17),
  'disk-read': disk(1.5, 2, 16, 15) + badge(fuchsia, true),
  'disk-write': disk(1.5, 2, 16, 15) + badge(blue, false),
  // A chip with its pins.
  cpu:
    [8.1, 11.1, 14.1].map((p) => `<rect class="k" x="${p}" y="1.8" width="1.8" height="3.6" rx="0.5" fill="${violetSoft}"/><rect class="k" x="${p}" y="18.6" width="1.8" height="3.6" rx="0.5" fill="${violetSoft}"/><rect class="k" x="1.8" y="${p}" width="3.6" height="1.8" rx="0.5" fill="${violetSoft}"/><rect class="k" x="18.6" y="${p}" width="3.6" height="1.8" rx="0.5" fill="${violetSoft}"/>`).join('') +
    `<rect class="k" x="4.8" y="4.8" width="14.4" height="14.4" rx="2.4" fill="${violet}"/>` +
    '<rect class="k w" x="8.8" y="8.8" width="6.4" height="6.4" rx="1.1"/>',
  // A memory module: its board, its chips and its contacts.
  memory:
    `<rect class="k" x="1.5" y="4.6" width="21" height="12.6" rx="1.8" fill="${sea}"/>` +
    [3.3, 9.5, 15.7].map((x) => `<rect class="k" x="${x}" y="7.2" width="5" height="5.6" rx="0.9" fill="${navy}"/>`).join('') +
    '<rect class="k w" x="1.5" y="17.2" width="21" height="3.8" rx="1"/>' +
    `<path stroke="${ink}" stroke-width="1" d="M4.7 18.3v1.7M7.3 18.3v1.7M9.9 18.3v1.7M14.1 18.3v1.7M16.7 18.3v1.7M19.3 18.3v1.7"/>`,
  // The jack of a network cable, with the arrow of what comes in and of what goes out.
  'net-in': jack + badge(blue, false),
  'net-out': jack + badge(fuchsia, true),
  // A stopwatch: its buttons, its dial and the slice of time that has passed.
  stopwatch:
    `<rect class="k" x="9.4" y="1.3" width="5.2" height="2.8" rx="0.9" fill="${indigo}"/>` +
    `<rect class="k" x="17.3" y="4.3" width="3.6" height="2.6" rx="0.9" fill="${indigo}" transform="rotate(45 19.1 5.6)"/>` +
    `<circle class="k" cx="12" cy="13.4" r="9" fill="${indigo}"/>` +
    '<circle class="k w" cx="12" cy="13.4" r="6.4"/>' +
    `<path class="k" d="M12 13.4V7A6.4 6.4 0 0 1 18.4 13.4Z" fill="${fuchsiaSoft}"/>` +
    `<path stroke="${ink}" stroke-width="1.5" d="M12 13.4L15.8 9.6"/>` +
    `<circle class="k" cx="12" cy="13.4" r="1.3" fill="${ink}"/>`,
  // A gauge: three bands of a dial and its needle.
  gauge:
    `<path class="k" d="M4.93 19.67A10 10 0 0 1 4.93 5.53L7.76 8.36A6 6 0 0 0 7.76 16.84Z" fill="${sky}"/>` +
    `<path class="k" d="M4.93 5.53A10 10 0 0 1 19.07 5.53L16.24 8.36A6 6 0 0 0 7.76 8.36Z" fill="${violet}"/>` +
    `<path class="k" d="M19.07 5.53A10 10 0 0 1 19.07 19.67L16.24 16.84A6 6 0 0 0 16.24 8.36Z" fill="${fuchsia}"/>` +
    '<path class="k" d="M12 12.6L16.4 6.6"/>' +
    '<circle class="k i" cx="12" cy="12.6" r="1.8"/>',
  // An envelope that leaves: the answer of a write going back to its producer.
  reply:
    `<rect class="k" x="2.6" y="5" width="13.4" height="9.6" rx="1.6" fill="${blueSoft}"/>` +
    '<path class="k" d="M2.9 6.2L9.3 10.6L15.7 6.2"/>' +
    `<circle class="k" cx="16.8" cy="16.4" r="5.6" fill="${violet}"/>` +
    '<path class="a" d="M20 16.4H14M16.3 14L13.9 16.4L16.3 18.8"/>',
  // A queue: cards that wait one behind the other.
  queue:
    `<rect class="k" x="5" y="2.8" width="17" height="5.4" rx="1.5" fill="${violetSoft}"/>` +
    `<rect class="k" x="3.5" y="9.3" width="17" height="5.4" rx="1.5" fill="${violet}"/>` +
    `<rect class="k" x="2" y="15.8" width="17" height="5.4" rx="1.5" fill="${indigo}"/>` +
    '<path class="a" d="M4.6 18.5H12.4"/>',
  // Two arrows against each other: what comes in and what goes out.
  flow:
    `<path class="k" d="M5.2 2.5H8.8V12.5H11.6L7 19.6L2.4 12.5H5.2Z" fill="${blue}"/>` +
    `<path class="k" d="M15.2 21.5H18.8V11.5H21.6L17 4.4L12.4 11.5H15.2Z" fill="${fuchsia}"/>`,
  // Copies of one page, one behind the other.
  copies:
    `<path class="k" d="M9.7 2.5H16.9L21.5 7V16.5A1.5 1.5 0 0 1 20 18H9.7A1.5 1.5 0 0 1 8.2 16.5V4A1.5 1.5 0 0 1 9.7 2.5Z" fill="${blueSoft}"/>` +
    '<path class="k" d="M16.9 2.5V7H21.5"/>' +
    `<path class="k" d="M4 7.8H11.4L16 12.4V21A1.5 1.5 0 0 1 14.5 22.5H4A1.5 1.5 0 0 1 2.5 21V9.3A1.5 1.5 0 0 1 4 7.8Z" fill="${blue}"/>` +
    '<path class="k" d="M11.4 7.8V12.4H16"/>' +
    '<path class="a" d="M5.3 16.4H12.6M5.3 19.2H10.4"/>',
  // A sheet with a turned corner and its lines: a note of the organization.
  note:
    `<path class="k" d="M5 2.5H14.5L19.5 7.5V20.5A1.5 1.5 0 0 1 18 22H5A1.5 1.5 0 0 1 3.5 20.5V4A1.5 1.5 0 0 1 5 2.5Z" fill="${sky}"/>` +
    `<path class="k" d="M14.5 2.5V7.5H19.5" fill="${blueSoft}"/>` +
    `<path stroke="${pink}" stroke-width="1.8" stroke-linecap="round" d="M7 11.2H16"/>` +
    '<path class="a" d="M7 14.8H16M7 18.2H12.2"/>',
  // A pipeline: three stages linked by arrows, the data of an application of Kafka Streams going through them.
  streams:
    `<path stroke="${pink}" stroke-width="1.6" d="M6.6 12L9.2 6.6M6.6 12L9.2 17.4M14.8 6.6L17.4 12M14.8 17.4L17.4 12"/>` +
    `<rect class="k" x="1" y="8.4" width="5.6" height="7.2" rx="1.5" fill="${sky}"/>` +
    `<rect class="k" x="9.2" y="3" width="5.6" height="7.2" rx="1.5" fill="${violet}"/>` +
    `<rect class="k" x="9.2" y="13.8" width="5.6" height="7.2" rx="1.5" fill="${blue}"/>` +
    `<rect class="k" x="17.4" y="8.4" width="5.6" height="7.2" rx="1.5" fill="${fuchsia}"/>`,
  // A crown, for the leaders.
  crown:
    `<path class="k" d="M3.6 19.6L2.9 7.9L8 12.3L12 5.4L16 12.3L21.1 7.9L20.4 19.6Z" fill="${violet}"/>` +
    `<rect class="k" x="3.6" y="15.6" width="16.8" height="4" rx="0.9" fill="${fuchsiaSoft}"/>` +
    [[2.9, 6.7], [12, 4.2], [21.1, 6.7]].map(([x, y]) => `<circle class="k" cx="${x}" cy="${y}" r="1.6" fill="${sky}"/>`).join(''),
  // Messages: letters one over the other.
  messages:
    `<rect class="k" x="7" y="2.8" width="15" height="10.6" rx="1.7" fill="${violetSoft}"/>` +
    `<rect class="k" x="2" y="9.2" width="17.6" height="12" rx="1.8" fill="${sky}"/>` +
    `<path class="k" d="M2.4 10.2H19.2L10.8 16.4Z" fill="${skySoft}"/>`,
  // A magnifying glass: a search.
  magnifier:
    `<circle class="k" cx="10.5" cy="10.5" r="6.5" fill="${skySoft}"/>` +
    `<path class="k" d="M15.4 15.4L21 21" stroke="${indigoDark}" stroke-width="2.6"/>`,
  // A cylinder: the data of a topic.
  cylinder:
    `<path class="k" d="M3.5 5.8V18.2C3.5 20.3 7.3 22 12 22C16.7 22 20.5 20.3 20.5 18.2V5.8Z" fill="${blue}"/>` +
    '<path class="k" d="M3.5 12C3.5 14.1 7.3 15.8 12 15.8C16.7 15.8 20.5 14.1 20.5 12"/>' +
    `<ellipse class="k" cx="12" cy="5.8" rx="8.5" ry="3.5" fill="${blueSoft}"/>`,
  // Two people: the consumers of a group.
  people:
    `<circle class="k" cx="16.8" cy="7.2" r="3" fill="${violet}"/>` +
    `<path class="k" d="M11 20.2C11 15.8 13.6 13.4 16.8 13.4C20 13.4 22.6 15.8 22.6 20.2Z" fill="${violet}"/>` +
    `<circle class="k" cx="8.2" cy="9" r="3.4" fill="${pink}"/>` +
    `<path class="k" d="M1.4 21.8C1.4 16.6 4.4 14.2 8.2 14.2C12 14.2 15 16.6 15 21.8Z" fill="${pink}"/>`,
  // An hourglass: the delay of a group.
  hourglass:
    `<path class="k w" d="M6.6 5.1H17.4V6.5C17.4 9.5 14.5 11 12 12C14.5 13 17.4 14.5 17.4 17.5V18.9H6.6V17.5C6.6 14.5 9.5 13 12 12C9.5 11 6.6 9.5 6.6 6.5Z"/>` +
    `<path class="k" d="M8.4 6.3H15.6C15.1 8.2 13.5 9.4 12 10C10.5 9.4 8.9 8.2 8.4 6.3Z" fill="${pink}"/>` +
    `<path class="k" d="M8.3 18.9C8.9 16.7 10.5 15.7 12 15.5C13.5 15.7 15.1 16.7 15.7 18.9Z" fill="${pink}"/>` +
    `<rect class="k" x="4.4" y="2.4" width="15.2" height="2.7" rx="1" fill="${indigo}"/>` +
    `<rect class="k" x="4.4" y="18.9" width="15.2" height="2.7" rx="1" fill="${indigo}"/>`,
  // A broom sweeping a few specks: the cleanup of what no longer serves.
  broom:
    `<path class="k" d="M14.6 2.6L18.2 6.2L12.4 12L8.8 8.4Z" fill="${indigo}"/>` +
    `<path class="k" d="M8.8 8.4L12.4 12L9.2 15.2C7.6 16.8 5.2 17.2 3.4 16.4C4.8 15.4 5 13.6 5.6 12.2Z" fill="${pink}"/>` +
    `<path stroke="${violet}" stroke-width="1.5" d="M6.4 13.4L9.6 16.6M5 15.6L7.2 17.8"/>` +
    `<circle cx="16.4" cy="17.4" r="1.7" fill="${sky}" stroke="none"/>` +
    `<circle cx="20" cy="14.6" r="1.2" fill="${fuchsia}" stroke="none"/>` +
    `<circle cx="19.4" cy="19.8" r="1.1" fill="${blue}" stroke="none"/>`,
  // A seal with a tick, and its ribbons: a commit is a validation.
  stamp:
    `<path class="k" d="M8.6 15.2L6.4 22.4L9.4 20.8L11.2 23L12.6 16Z" fill="${pink}"/>` +
    `<path class="k" d="M15.4 15.2L17.6 22.4L14.6 20.8L12.8 23L11.4 16Z" fill="${pink}"/>` +
    `<polygon class="k" fill="${indigo}" points="12,1.5 13.69,3.09 15.96,2.55 16.62,4.78 18.85,5.44 18.31,7.71 19.91,9.4 18.31,11.09 18.85,13.36 16.62,14.02 15.96,16.25 13.69,15.71 12,17.3 10.31,15.71 8.04,16.25 7.38,14.02 5.15,13.36 5.69,11.09 4.09,9.4 5.69,7.71 5.15,5.44 7.38,4.78 8.04,2.55 10.31,3.09"/>` +
    `<circle class="k" cx="12" cy="9.4" r="4.9" fill="${blueSoft}"/>` +
    '<path class="a" d="M9.5 9.6L11.4 11.5L14.8 7.7"/>',
  // A clipboard with a ticked line and two to read: the checks of the settings.
  checklist:
    `<path class="k w" d="M4.6 4.6H19.4V22H4.6Z"/>` +
    `<rect class="k" x="8.4" y="2" width="7.2" height="4.2" rx="1.2" fill="${indigo}"/>` +
    `<path class="a" d="M7.2 10.3L8.5 11.6L10.8 8.8" stroke="${sky}"/>` +
    `<path stroke="${violet}" stroke-width="1.8" stroke-linecap="round" d="M12.4 10.2H16.6"/>` +
    `<circle class="k" cx="8.9" cy="15.4" r="1.7" fill="${pink}"/>` +
    `<path stroke="${violet}" stroke-width="1.8" stroke-linecap="round" d="M12.4 15.4H16.6"/>` +
    `<circle class="k" cx="8.9" cy="19.2" r="1.7" fill="${fuchsiaSoft}"/>` +
    `<path stroke="${violet}" stroke-width="1.8" stroke-linecap="round" d="M12.4 19.2H15"/>`,
  // A certificate: a sheet with its lines and the seal that signs it, for the certificates that end.
  certificate:
    `<path class="k w" d="M2.5 3.5H21.5V16.2H2.5Z"/>` +
    `<path stroke="${sky}" stroke-width="2" stroke-linecap="round" d="M6 7.4H18M6 11.2H12.6"/>` +
    `<path class="k" d="M14.4 15.6L13.4 22.6L16.4 21L19.4 22.6L18.4 15.6Z" fill="${pink}"/>` +
    `<circle class="k" cx="16.4" cy="14.6" r="3.6" fill="${indigo}"/>` +
    `<circle cx="16.4" cy="14.6" r="1.2" fill="${blueSoft}"/>`,
  // A bell: an alert that rang for it (a line of the journal that notified).
  bell:
    `<circle class="k" cx="12" cy="3.6" r="1.7" fill="${blueSoft}"/>` +
    `<path class="k" d="M12 4.6C8.6 4.6 6.6 7.2 6.6 10.6V15.8H17.4V10.6C17.4 7.2 15.4 4.6 12 4.6Z" fill="${violet}"/>` +
    `<path stroke="${violetSoft}" stroke-width="1.5" d="M9.2 10C9.4 8.6 10.3 7.6 11.5 7.2"/>` +
    `<rect class="k" x="4" y="15.8" width="16" height="2.4" rx="1.2" fill="${fuchsia}"/>` +
    `<path class="k" d="M9.6 18.2C9.6 19.7 10.6 20.9 12 20.9C13.4 20.9 14.4 19.7 14.4 18.2Z" fill="${pink}"/>`,
  // A box with a crown: a controller of the metadata quorum.
  controller:
    `<rect class="k" x="4" y="9.4" width="16" height="12.2" rx="2.2" fill="${indigo}"/>` +
    '<rect class="k w" x="6.6" y="12" width="10.8" height="2.2" rx="0.8"/>' +
    '<rect class="k w" x="6.6" y="16" width="6.2" height="2.2" rx="0.8"/>' +
    `<circle class="k" cx="16.6" cy="17.1" r="1.3" fill="${skySoft}"/>` +
    `<path class="k" d="M6.4 8.2L5.2 3.4L9.2 5.8L12 2.4L14.8 5.8L18.8 3.4L17.6 8.2Z" fill="${violet}"/>`,
  // The brain of the cluster: its active controller. Pink and fuchsia, with the outline of its folds.
  brain:
    `<path class="k" d="M12 4.6C10.9 3.2 8.7 3 7.5 4.2C5.7 4.1 4.3 5.6 4.5 7.3C3.1 8.1 2.7 10 3.5 11.3C2.7 12.7 3.1 14.6 4.5 15.3C4.5 17.1 6 18.4 7.7 18.3C8.7 19.7 10.9 19.8 12 18.6C13.1 19.8 15.3 19.7 16.3 18.3C18 18.4 19.5 17.1 19.5 15.3C20.9 14.6 21.3 12.7 20.5 11.3C21.3 10 20.9 8.1 19.5 7.3C19.7 5.6 18.3 4.1 16.5 4.2C15.3 3 13.1 3.2 12 4.6Z" fill="#e062b8"/><path d="M12 4.6C13.1 3.2 15.3 3 16.5 4.2C18.3 4.1 19.7 5.6 19.5 7.3C20.9 8.1 21.3 10 20.5 11.3C21.3 12.7 20.9 14.6 19.5 15.3C19.5 17.1 18 18.4 16.3 18.3C15.3 19.7 13.1 19.8 12 18.6Z" fill="#d946ef" stroke="none"/><path class="k" d="M12 4.6V18.6M12 18.6V21.4" /><path d="M7.2 9.4C8.8 8.6 10 9.6 10 11M16.8 9.4C15.2 8.6 14 9.6 14 11M7 14.4C8.4 13.8 9.6 14.4 10 15.6M17 14.4C15.6 13.8 14.4 14.4 14 15.6" stroke="#f0abfc" stroke-width="1.4" fill="none"/><path class="k" d="M12 4.6C10.9 3.2 8.7 3 7.5 4.2C5.7 4.1 4.3 5.6 4.5 7.3C3.1 8.1 2.7 10 3.5 11.3C2.7 12.7 3.1 14.6 4.5 15.3C4.5 17.1 6 18.4 7.7 18.3C8.7 19.7 10.9 19.8 12 18.6C13.1 19.8 15.3 19.7 16.3 18.3C18 18.4 19.5 17.1 19.5 15.3C20.9 14.6 21.3 12.7 20.5 11.3C21.3 10 20.9 8.1 19.5 7.3C19.7 5.6 18.3 4.1 16.5 4.2C15.3 3 13.1 3.2 12 4.6Z" fill="none"/>`,
  // A rack: a cabinet with three units.
  rack:
    `<rect class="k w" x="4" y="2.2" width="16" height="19.6" rx="2.2"/><rect class="k" x="6.4" y="4.6" width="11.2" height="4" rx="1" fill="#5b63e8"/><rect class="k" x="6.4" y="10" width="11.2" height="4" rx="1" fill="#4f6ef0"/><rect class="k" x="6.4" y="15.4" width="11.2" height="4" rx="1" fill="#8b5cf6"/><circle cx="15" cy="6.6" r=".9" fill="#9fdcfa" stroke="none"/><circle cx="15" cy="12" r=".9" fill="#9fdcfa" stroke="none"/><circle cx="15" cy="17.4" r=".9" fill="#9fdcfa" stroke="none"/>`,
  // A machine seen from the front: a chassis with four drive bays.
  host:
    `<rect class="k" x="2.5" y="4" width="19" height="16" rx="2.4" fill="#2d4a9e"/><rect class="k" x="4.4" y="7" width="3.4" height="10" rx=".9" fill="#38bdf8"/><rect class="k" x="8.7" y="7" width="3.4" height="10" rx=".9" fill="#8b5cf6"/><rect class="k" x="13" y="7" width="3.4" height="10" rx=".9" fill="#d946ef"/><rect class="k" x="17.3" y="7" width="3.4" height="10" rx=".9" fill="#9fdcfa"/>`,
  // A broker: two stacked servers, drawn as in the navigation mock-up.
  broker:
    `<rect class="k" x="3" y="2.8" width="18" height="8" rx="2" fill="#4f6ef0"/><rect class="k" x="3" y="12.8" width="18" height="8" rx="2" fill="#8b5cf6"/><circle cx="6.8" cy="6.8" r="1.2" fill="#9fdcfa" stroke="none"/><circle cx="6.8" cy="16.8" r="1.2" fill="#9fdcfa" stroke="none"/><path stroke="#9fdcfa" stroke-width="1.5" d="M11 6.8H17.6M11 16.8H17.6"/>`,
  // A shield with a bar across: a broker set aside (fenced) by its controller. The bar is amber, the one colour
  // of a state here: it is the warning of the problem that the drawing flags.
  fence:
    '<path class="k w" d="M12 2.4L19.6 5.2V11.6C19.6 16 16.4 19.6 12 21.2C7.6 19.6 4.4 16 4.4 11.6V5.2Z"/>' +
    '<path stroke="#f0a93b" stroke-width="3.2" stroke-linecap="round" d="M8.2 12H15.8"/>',
  // A triangle with its mark: something an answer leaves out, or a limit. Amber, like the states.
  caution:
    '<path class="k" d="M12 3.2L21.2 19.6H2.8Z" fill="#f0bf63"/>' +
    `<path stroke="${ink}" stroke-width="1.8" d="M12 9.5V14"/><circle cx="12" cy="16.9" r="1.1" fill="${ink}" stroke="none"/>`,
  // The chart of an answer of the assistant: a curve with its area, and a ranking in bars, each on its sheet.
  'chart-line':
    '<rect class="k w" x="2.5" y="3.5" width="19" height="17" rx="2.6"/>' +
    `<path d="M5 17.5L9 11l3.5 3 4-7 2.5 4.5V17.5Z" fill="${sky}" fill-opacity="0.6" stroke="none"/>` +
    `<path d="M5 17.5L9 11l3.5 3 4-7 2.5 4.5" stroke="${navy}" stroke-width="1.9"/>`,
  'chart-bars':
    '<rect class="k w" x="2.5" y="3.5" width="19" height="17" rx="2.6"/>' +
    `<rect x="5.5" y="6.5" width="12.5" height="3" rx="1.5" fill="${navy}" stroke="none"/>` +
    `<rect x="5.5" y="10.5" width="8.5" height="3" rx="1.5" fill="${fuchsia}" stroke="none"/>` +
    `<rect x="5.5" y="14.5" width="4.5" height="3" rx="1.5" fill="${sea}" stroke="none"/>`,
  // The tabs of the menu of a cluster, as drawn in the navigation mock-up.
  // A dashboard: a sheet with two tiles and four bars, the overview of a cluster.
  overview:
    '<rect class="k w" x="2.5" y="3" width="19" height="18" rx="2.6"/>' +
    `<rect class="k" x="5" y="5.6" width="6" height="5.2" rx="1.1" fill="${blue}"/>` +
    `<rect class="k" x="12.8" y="5.6" width="6.2" height="5.2" rx="1.1" fill="${fuchsia}"/>` +
    `<rect x="5.2" y="14.4" width="2.8" height="4.2" rx=".7" fill="${sky}" stroke="none"/>` +
    `<rect x="9.2" y="12.6" width="2.8" height="6" rx=".7" fill="${violet}" stroke="none"/>` +
    `<rect x="13.2" y="15.4" width="2.8" height="3.2" rx=".7" fill="${pink}" stroke="none"/>` +
    `<rect x="17" y="13.6" width="2" height="5" rx=".7" fill="${navy}" stroke="none"/>`,
  // Three columns of nodes joined by ribbons: the chain machine, member, partition, broker.
  chain:
    '<rect class="k w" x="2.5" y="3" width="19" height="18" rx="2.6"/>' +
    `<path d="M7 7.6C10 7.6 10 12 12 12S14 16.4 17 16.4" fill="none" stroke="${sky}" stroke-width="2.6" stroke-linecap="round"/>` +
    `<path d="M7 16.4C10 16.4 10 12 12 12" fill="none" stroke="${fuchsiaSoft}" stroke-width="2" stroke-linecap="round"/>` +
    `<rect class="k" x="4.6" y="5.6" width="2.8" height="4" rx=".8" fill="${blue}"/>` +
    `<rect class="k" x="4.6" y="14.4" width="2.8" height="4" rx=".8" fill="${violet}"/>` +
    `<rect class="k" x="10.6" y="9.8" width="2.8" height="4.4" rx=".8" fill="${fuchsia}"/>` +
    `<rect class="k" x="16.6" y="14.2" width="2.8" height="4.4" rx=".8" fill="${navy}"/>` +
    `<rect class="k" x="16.6" y="5.4" width="2.8" height="4.4" rx=".8" fill="${sea}"/>`,
  // A folder with its lines: a family of topics.
  folder:
    `<path class="k" d="M2.5 6.2A1.7 1.7 0 0 1 4.2 4.5H9.4L11.5 6.8H19.8A1.7 1.7 0 0 1 21.5 8.5V10H2.5Z" fill="${violetSoft}"/>` +
    `<path class="k" d="M2.5 10A1.5 1.5 0 0 1 4 8.5H20A1.5 1.5 0 0 1 21.5 10V18.8A1.7 1.7 0 0 1 19.8 20.5H4.2A1.7 1.7 0 0 1 2.5 18.8Z" fill="${blue}"/>` +
    '<path class="a" d="M6 13H12M6 16.2H9.6"/>',
  // A head with two branches below it: a team and its members.
  team:
    `<path stroke="${pink}" stroke-width="1.7" d="M12 9V12.4M12 12.4H5.8V15M12 12.4H18.2V15"/>` +
    `<circle class="k" cx="12" cy="6" r="3.6" fill="${violet}"/>` +
    `<circle class="k" cx="5.8" cy="18.4" r="3.2" fill="${sky}"/>` +
    `<circle class="k" cx="18.2" cy="18.4" r="3.2" fill="${fuchsia}"/>`,
  // A journal: dots on a rail and the lines they stand for.
  events:
    '<rect class="k w" x="3" y="2.8" width="18" height="18.4" rx="2.6"/>' +
    `<path stroke="${blueSoft}" stroke-width="1.6" d="M8 8V16.4"/>` +
    `<circle class="k" cx="8" cy="7.6" r="1.9" fill="${blue}"/>` +
    `<circle class="k" cx="8" cy="12" r="1.9" fill="${fuchsia}"/>` +
    `<circle class="k" cx="8" cy="16.4" r="1.9" fill="${sky}"/>` +
    `<path stroke="${ink}" stroke-width="1.4" opacity=".7" d="M11.6 7.6H18M11.6 12H17M11.6 16.4H15.6"/>`,
  // A ledger: a bound book, its pages and a ribbon, for the audit journal (who did what, kept).
  journal:
    `<path class="k" d="M4.4 3.2H18.6A1.6 1.6 0 0 1 20.2 4.8V20.2H6A1.6 1.6 0 0 1 4.4 18.6Z" fill="${indigo}"/>` +
    `<path class="k w" d="M7.6 3.2H18.2V18.4H7.6Z"/>` +
    `<path stroke="${blueSoft}" stroke-width="1.6" d="M10 7.8H16M10 11H16M10 14.2H13.6"/>` +
    `<path class="k" d="M15.4 3.2V9.6L16.9 8.4L18.4 9.6V3.2Z" fill="${pink}"/>` +
    `<circle class="k" cx="17.4" cy="18.6" r="3.3" fill="${sky}"/>` +
    '<path class="a" d="M15.9 18.6L17 19.7L19 17.4"/>',
  // Two disks and an arrow from one to the other: a reassignment of partitions.
  reassign:
    `<rect class="k" x="1.2" y="5" width="7.6" height="14" rx="2" fill="${indigo}"/>` +
    '<circle class="k w" cx="5" cy="12" r="2.3"/>' +
    `<rect class="k" x="15.2" y="5" width="7.6" height="14" rx="2" fill="${blue}"/>` +
    '<circle class="k w" cx="19" cy="12" r="2.3"/>' +
    `<path class="k" d="M9.4 10.2H12.4V7.6L16.2 12L12.4 16.4V13.8H9.4Z" fill="${pink}"/>`,
  // A sheet with two ticks under a clip: an operation declared and followed.
  operations:
    `<rect class="k" x="4.5" y="3.6" width="15" height="18" rx="2" fill="#f0bf63"/>` +
    `<rect class="k" x="8.5" y="2" width="7" height="3.4" rx="1.2" fill="${violet}"/>` +
    '<path stroke="#2f7f6a" stroke-width="1.8" d="M7.6 10.2l1.4 1.4 2.4-2.6"/>' +
    '<path stroke="#2f7f6a" stroke-width="1.8" d="M7.6 15.6l1.4 1.4 2.4-2.6"/>' +
    `<path stroke="${ink}" stroke-width="1.5" d="M13.4 10.6H17M13.4 16H17"/>`,
  // A turning arrow and a play mark: a replay of messages.
  replay:
    '<path d="M12 3.8A8.2 8.2 0 1 1 4.2 14.6" stroke="var(--pic-line)" stroke-width="4.4"/>' +
    `<path d="M12 3.8A8.2 8.2 0 1 1 4.2 14.6" stroke="${violet}" stroke-width="2.4"/>` +
    `<path class="k" d="M12.4 .9V6.7L8 3.8Z" fill="${violet}"/>` +
    `<path class="k" d="M10 8.6L16 12L10 15.4Z" fill="${fuchsia}"/>`,
  // A shield with a keyhole: the security of the cluster.
  shield:
    `<path class="k" d="M12 2.4L19.6 5.2V11.6C19.6 16 16.4 19.6 12 21.2C7.6 19.6 4.4 16 4.4 11.6V5.2Z" fill="${blue}"/>` +
    `<path d="M12 2.4L19.6 5.2V11.6C19.6 16 16.4 19.6 12 21.2Z" fill="${violet}" stroke="none"/>` +
    '<path class="k" d="M12 2.4L19.6 5.2V11.6C19.6 16 16.4 19.6 12 21.2C7.6 19.6 4.4 16 4.4 11.6V5.2Z"/>' +
    '<circle class="k w" cx="12" cy="10" r="2.3"/>' +
    '<path class="a" d="M12 12.4V15.6"/>',
  // A table with its header and its fields: a schema.
  schema:
    '<rect class="k w" x="3" y="3" width="18" height="18" rx="2.6"/>' +
    `<path class="k" d="M3 8.2V5.6A2.6 2.6 0 0 1 5.6 3H18.4A2.6 2.6 0 0 1 21 5.6V8.2Z" fill="${violet}"/>` +
    `<rect x="5.6" y="10.6" width="2.8" height="2.6" rx=".7" fill="${sky}" stroke="none"/>` +
    `<rect x="8.8" y="14" width="2.8" height="2.6" rx=".7" fill="${fuchsia}" stroke="none"/>` +
    `<rect x="8.8" y="17.4" width="2.8" height="2" rx=".6" fill="${blue}" stroke="none"/>` +
    `<path stroke="${ink}" stroke-width="1.3" opacity=".7" d="M10.4 11.9H18M13.4 15.3H17.4M13.4 18.4H16"/>`,
  // A plug: a connector of Kafka Connect.
  plug:
    `<rect class="k" x="7.8" y="1.6" width="2.6" height="5.6" rx=".8" fill="${violetSoft}"/>` +
    `<rect class="k" x="13.6" y="1.6" width="2.6" height="5.6" rx=".8" fill="${violetSoft}"/>` +
    `<rect class="k" x="10.2" y="17" width="3.6" height="5.2" rx="1" fill="${indigo}"/>` +
    `<path class="k" d="M5.2 7H18.8V11.4A6.8 6.8 0 0 1 12 18.2A6.8 6.8 0 0 1 5.2 11.4Z" fill="${fuchsia}"/>` +
    '<path class="a" d="M8.6 11.2H15.4"/>',
  // A pennant on its pole: what an operator marked critical, to be dealt with first.
  critical:
    `<circle class="k" cx="5.6" cy="20.2" r="2" fill="${sky}"/>` +
    `<rect class="k" x="4.4" y="2.6" width="2.4" height="17" rx="1.2" fill="${indigo}"/>` +
    `<path class="k" d="M6.8 4.4H20.6L16.8 9.2L20.6 14H6.8Z" fill="${fuchsia}"/>` +
    `<path class="k" d="M6.8 4.4H12.4V14H6.8Z" fill="${violet}"/>`,
  // A hub and its three nodes: one cluster. For the header (not used yet).
  cluster:
    `<path stroke="${pink}" stroke-width="1.7" d="M12 12L12 4.4M12 12L4.8 17.6M12 12L19.2 17.6"/>` +
    `<circle class="k" cx="12" cy="4.6" r="2.7" fill="${sky}"/>` +
    `<circle class="k" cx="4.8" cy="18" r="2.7" fill="${fuchsia}"/>` +
    `<circle class="k" cx="19.2" cy="18" r="2.7" fill="${violet}"/>` +
    `<circle class="k" cx="12" cy="12" r="3.6" fill="${indigo}"/>`,
  // Four tiles: all the clusters. For the header (not used yet).
  clusters:
    `<rect class="k" x="2.6" y="2.6" width="8.6" height="8.6" rx="2.2" fill="${blue}"/>` +
    `<rect class="k" x="12.8" y="2.6" width="8.6" height="8.6" rx="2.2" fill="${fuchsia}"/>` +
    `<rect class="k" x="2.6" y="12.8" width="8.6" height="8.6" rx="2.2" fill="${violet}"/>` +
    `<rect class="k" x="12.8" y="12.8" width="8.6" height="8.6" rx="2.2" fill="${sky}"/>`,
  // A client machine (a screen on a stand), a sub-network (a node and its three branches), a coordinator (two servers and a star) and a balance (two pans).
  machine:
    '<rect class="k" x="2.5" y="3.5" width="19" height="12.5" rx="1.8" fill="#38bdf8"/><rect x="4.6" y="5.6" width="14.8" height="8.3" rx=".8" fill="#e0f2fe"/><path d="M6.4 11.6L9 9.2L11.2 11L14.4 7.6L17.6 10.4" stroke="#0369a1" stroke-width="1.3"/><path class="k" d="M9.6 16V19.2M14.4 16V19.2"/><rect class="k" x="6.8" y="19.2" width="10.4" height="2" rx=".8" fill="#94a3b8"/>',
  subnet:
    '<path d="M12 7.4V11.6M12 11.6L5.4 16.2M12 11.6L18.6 16.2" stroke="#e062b8" stroke-width="1.7"/><rect class="k" x="8.4" y="2.4" width="7.2" height="5.4" rx="1.4" fill="#8b5cf6"/><rect class="k" x="1.8" y="15.6" width="7.2" height="5.4" rx="1.4" fill="#38bdf8"/><rect class="k" x="15" y="15.6" width="7.2" height="5.4" rx="1.4" fill="#34d399"/>',
  coordinator:
    '<rect class="k" x="2.6" y="3.4" width="13.6" height="7" rx="1.8" fill="#4f6ef0"/><rect class="k" x="2.6" y="12" width="13.6" height="7" rx="1.8" fill="#6d8af5"/><circle cx="5.6" cy="6.9" r=".9" fill="#a7f3d0"/><circle cx="5.6" cy="15.5" r=".9" fill="#a7f3d0"/><path class="k" d="M18.6 6.2L19.9 9L22.8 9.3L20.6 11.2L21.3 14.1L18.6 12.6L15.9 14.1L16.6 11.2L14.4 9.3L17.3 9Z" fill="#fbbf24"/>',
  balance:
    '<path class="k" d="M12 3.6V19.6M5.2 6.4H18.8" stroke-width="1.6"/><path class="k" d="M2.4 13L5.2 6.4L8 13Z" fill="#fde68a"/><path class="k" d="M16 13L18.8 6.4L21.6 13Z" fill="#fde68a"/><path class="k" d="M2.4 13A2.8 2 0 0 0 8 13Z" fill="#f59e0b"/><path class="k" d="M16 13A2.8 2 0 0 0 21.6 13Z" fill="#38bdf8"/><rect class="k" x="8" y="19.6" width="8" height="2" rx=".8" fill="#94a3b8"/><circle cx="12" cy="3.6" r="1.3" fill="#e062b8"/>',
  // A padlock: a cluster that is read-only. For the header (not used yet).
  lock:
    '<path class="k" stroke-width="3.6" d="M7.8 11V7.6A4.2 4.2 0 0 1 16.2 7.6V11"/>' +
    `<path d="M7.8 11V7.6A4.2 4.2 0 0 1 16.2 7.6V11" stroke="${skySoft}" stroke-width="1.5"/>` +
    `<rect class="k" x="4.4" y="10.6" width="15.2" height="10.8" rx="2.3" fill="${violet}"/>` +
    '<circle class="k w" cx="12" cy="14.8" r="1.5"/>' +
    '<path class="a" d="M12 16V18.4"/>',
  // A camera: take a photo of a view, for the composed message.
  camera:
    '<rect class="k" x="8" y="3.6" width="8" height="4.6" rx="1.4" fill="#fbbf24"/><rect class="k" x="2" y="6.6" width="20" height="13.6" rx="2.6" fill="#4f6ef0"/><circle class="k w" cx="12" cy="13.4" r="4.8"/><circle class="k" cx="12" cy="13.4" r="2.6" fill="#38bdf8"/><circle cx="18.8" cy="9.4" r="1" fill="#fde68a"/>',
  // An envelope with its seal: the composed message.
  mail:
    '<rect class="k w" x="2" y="4.6" width="20" height="14.8" rx="2"/><path class="k" d="M2.6 5.4L12 13L21.4 5.4" fill="#a8c4fa"/><circle class="k" cx="18.6" cy="17.4" r="3" fill="#e062b8"/>',
  // The chronicle (v33, D4a): a gesture of a person in Koncierge, a change that a person declared, an annotation, a configuration.
  gesture:
    `<rect class="k" x="6" y="17" width="11.5" height="5.2" rx="1.4" fill="${blue}"/>` +
    `<path class="k" d="M7 17V11.2a1.5 1.5 0 0 1 3 0V4.4a1.6 1.6 0 0 1 3.2 0V10l4.6 1.1c1.4.4 1.9 1.5 1.7 2.7L18.6 17Z" fill="${fuchsiaSoft}"/>` +
    `<path stroke="${ink}" d="M13.2 10v2.6M16 10.8v2.2"/>`,
  declared:
    `<path class="k" d="M8.6 15.2L6.4 22.4L9.4 20.8L11.2 23L12.6 16Z" fill="${pink}"/>` +
    `<path class="k" d="M15.4 15.2L17.6 22.4L14.6 20.8L12.8 23L11.4 16Z" fill="${pink}"/>` +
    `<polygon class="k" fill="${indigo}" points="12,1.5 13.69,3.09 15.96,2.55 16.62,4.78 18.85,5.44 18.31,7.71 19.91,9.4 18.31,11.09 18.85,13.36 16.62,14.02 15.96,16.25 13.69,15.71 12,17.3 10.31,15.71 8.04,16.25 7.38,14.02 5.15,13.36 5.69,11.09 4.09,9.4 5.69,7.71 5.15,5.44 7.38,4.78 8.04,2.55 10.31,3.09"/>` +
    `<circle class="k" cx="12" cy="9.4" r="4.9" fill="${blueSoft}"/>` +
    '<path class="a" d="M9.5 9.6L11.4 11.5L14.8 7.7"/>',
  annotation:
    `<path class="k" d="M3 6.5H19.5V16L14.8 21H3Z" fill="${skySoft}"/>` +
    `<path class="k" d="M19.5 16H14.8V21Z" fill="${sky}"/>` +
    `<path stroke="${ink}" stroke-width="1.4" d="M6 12.2H16.4M6 15.6H12.6"/>` +
    `<circle class="k" cx="11.3" cy="5" r="3" fill="${pink}"/>`,
  configuration:
    '<path class="k" d="M4 6.5H20" stroke-width="2"/><path class="k" d="M4 12H20" stroke-width="2"/><path class="k" d="M4 17.5H20" stroke-width="2"/>' +
    `<circle class="k" cx="8.5" cy="6.5" r="2.7" fill="${fuchsia}"/><circle class="k" cx="15.5" cy="12" r="2.7" fill="${sky}"/><circle class="k" cx="10" cy="17.5" r="2.7" fill="${indigo}"/>`,
  // A magnifying glass: « Zoomer ici ».
  zoom:
    `<path class="k" d="M15.6 15.6L21 21" stroke-width="3.2"/><path d="M15.6 15.6L21 21" stroke="${indigo}" stroke-width="1.6"/>` +
    `<circle class="k" cx="10" cy="10" r="7.2" fill="${skySoft}"/>` +
    '<circle class="k w" cx="10" cy="10" r="4.6"/>' +
    `<path stroke="${blue}" stroke-width="1.4" d="M7.6 8.4A3 3 0 0 1 9.4 7"/>`,
  // A funnel: « Filtrer sur lui ».
  filter:
    `<path class="k" d="M2.5 3.8H21.5L14.2 12.4V20.2L9.8 17.8V12.4Z" fill="${violet}"/>` +
    `<path class="k" d="M2.5 3.8H21.5L20 5.6H4Z" fill="${violetSoft}"/>` +
    `<circle cx="18.6" cy="17.6" r="1.4" fill="${fuchsia}"/><circle cx="16.4" cy="21" r="1" fill="${fuchsiaSoft}"/>`,
  // A target: « Centrer ici ».
  cible:
    `<circle class="k" cx="12" cy="12" r="9.4" fill="${fuchsiaSoft}"/>` +
    `<circle class="k" cx="12" cy="12" r="6.2" fill="${fuchsia}"/>` +
    '<circle class="k w" cx="12" cy="12" r="3.2"/>' +
    `<circle class="k" cx="12" cy="12" r="1.2" fill="${indigoDark}"/>` +
    `<path stroke="${ink}" stroke-width="1.4" d="M12 1.2V4.4M12 19.6V22.8M1.2 12H4.4M19.6 12H22.8"/>`,
  // A star, the mark of the personal dashboard.
  star: '<path class="k" d="M12 2.2l2.9 6.2 6.8.8-5 4.7 1.3 6.7L12 17.1l-6 3.5 1.3-6.7-5-4.7 6.8-.8z" fill="#ffc83a"/><path d="M12 5.2l1.6 3.6" stroke="#fff8d0" stroke-width="1.4"/>',
  // A curve that goes up, on its two axes: what changes with time.
  curve:
    `<path d="M4.6 18.4C8 18 9 12.6 12 12.2C15 11.8 16 7 20 5.4V19.4H4.6Z" fill="${skySoft}" stroke="none"/>` +
    `<path d="M4.6 18.4C8 18 9 12.6 12 12.2C15 11.8 16 7 20 5.4" stroke="${indigo}" stroke-width="2.2"/>` +
    '<path class="k" stroke-width="1.6" d="M3 3.4V20.8H21.4"/>' +
    `<circle class="k" cx="20" cy="5.4" r="2.2" fill="${fuchsia}"/>`,
  // One person, next to the two of `people`.
  person:
    `<circle class="k" cx="12" cy="7.6" r="4.4" fill="${pink}"/>` +
    `<path class="k" d="M3.8 21.8C3.8 16 7.4 13.4 12 13.4C16.6 13.4 20.2 16 20.2 21.8Z" fill="${violet}"/>`,
  // The bell of `bell` struck through: silenced.
  'bell-off':
    `<circle class="k" cx="12" cy="3.6" r="1.7" fill="${blueSoft}"/>` +
    `<path class="k" d="M12 4.6C8.6 4.6 6.6 7.2 6.6 10.6V15.8H17.4V10.6C17.4 7.2 15.4 4.6 12 4.6Z" fill="${violetSoft}"/>` +
    `<rect class="k" x="4" y="15.8" width="16" height="2.4" rx="1.2" fill="${blueSoft}"/>` +
    `<path class="k" d="M9.6 18.2C9.6 19.7 10.6 20.9 12 20.9C13.4 20.9 14.4 19.7 14.4 18.2Z" fill="${blueSoft}"/>` +
    `<path class="k" stroke-width="4.2" d="M3.6 3.6L20.4 20.4"/><path d="M3.6 3.6L20.4 20.4" stroke="${fuchsia}" stroke-width="2"/>`,
  // An eye struck through: hidden, not watched.
  'eye-off':
    '<path class="k w" d="M2 12C4.6 7.2 8 5.4 12 5.4S19.4 7.2 22 12C19.4 16.8 16 18.6 12 18.6S4.6 16.8 2 12Z"/>' +
    `<circle class="k" cx="12" cy="12" r="4" fill="${sky}"/>` +
    `<circle cx="12" cy="12" r="1.6" fill="${ink}" stroke="none"/>` +
    `<path class="k" stroke-width="4.2" d="M4 3.6L20 20.4"/><path d="M4 3.6L20 20.4" stroke="${fuchsia}" stroke-width="2"/>`,
  // A blank sheet with its turned corner: a page, a document (`note` is the written one).
  sheet:
    '<path class="k w" d="M5 2.5H14.5L19.5 7.5V20.5A1.5 1.5 0 0 1 18 22H5A1.5 1.5 0 0 1 3.5 20.5V4A1.5 1.5 0 0 1 5 2.5Z"/>' +
    `<path class="k" d="M14.5 2.5V7.5H19.5Z" fill="${violet}"/>` +
    `<path stroke="${blueSoft}" stroke-width="1.8" d="M7 12H16M7 15.4H16M7 18.6H12"/>`,
  // How a screen shows what it has: boxes joined by what goes between them; rows under a head.
  drawing:
    `<path stroke="${violetSoft}" stroke-width="3.2" d="M9 12C13 12 11.5 6.5 15.5 6.5"/><path stroke="${blueSoft}" stroke-width="3.2" d="M9 12C13 12 11.5 17.5 15.5 17.5"/>` +
    `<rect class="k" x="2.5" y="8" width="7" height="8" rx="1.8" fill="${indigo}"/>` +
    `<rect class="k" x="15" y="3" width="6.5" height="7" rx="1.8" fill="${fuchsia}"/><rect class="k" x="15" y="14" width="6.5" height="7" rx="1.8" fill="${sky}"/>`,
  table:
    '<rect class="k w" x="2.5" y="4" width="19" height="16" rx="2"/>' +
    `<path class="k" d="M2.5 9.2V6A2 2 0 0 1 4.5 4H19.5A2 2 0 0 1 21.5 6V9.2Z" fill="${blue}"/>` +
    `<path stroke="${blueSoft}" stroke-width="1.8" d="M5.5 12.8H8M11 12.8H18.5M5.5 16.6H8M11 16.6H18.5"/>`,
} satisfies Record<string, string>;

/** What a curve measures, as a pictogram. */
export type Picto = keyof typeof pictos;
