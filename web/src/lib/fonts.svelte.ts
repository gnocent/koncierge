// A text measured before the fonts of the page have come is measured with another one: every measure of `fitText.ts` reads this count,
// which moves when they are there.
import { measuredWith } from './fitText';

let come = $state(0);
const again = () => {
  come++;
};
void document.fonts.ready.then(again);
document.fonts.addEventListener('loadingdone', again);
measuredWith(() => come);
