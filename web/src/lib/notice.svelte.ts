// What the last action did, said once at the top of the cluster screens: it
// outlives the page of an object that no longer exists.
export interface Notice {
  text: string;
  href?: string;
  link?: string;
  /** A second way on: where to read what the action changed. */
  more?: { href: string; link: string };
}

class Notices {
  current = $state.raw<Notice | null>(null);

  show(n: Notice) {
    this.current = n;
  }

  clear() {
    this.current = null;
  }
}

export const notice = new Notices();
