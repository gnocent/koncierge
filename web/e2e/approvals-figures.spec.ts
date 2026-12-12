import { test, expect } from '@playwright/test';
import { approvalsFigures, APPROVALS_PAGE, MEDIAN_DAYS } from '../src/lib/approvalsFigures';
import type { ApprovalRequest } from '../src/lib/api/actions';

// v34 E3b.5: the figures of the band of the approvals, outside the browser (pure function, the instant is given).
const NOW = 10_000_000_000;
const H = 3_600_000;
const req = (id: number, o: Partial<ApprovalRequest> = {}): ApprovalRequest => ({
  id,
  cluster: 'approvals',
  kind: 'topic.delete',
  target: 'orders',
  destructive: false,
  author: 'auteur',
  state: 'pending',
  created: NOW - 2 * H,
  expires: NOW + 22 * H,
  can_decide: false,
  ...o,
});
const done = (id: number, state: ApprovalRequest['state'], agoDecided: number, delay: number, o: Partial<ApprovalRequest> = {}) =>
  req(id, { state, created: NOW - agoDecided - delay, decided: NOW - agoDecided, expires: NOW - agoDecided + 24 * H, ...o });

test.describe('the figures of the band of the approvals', () => {
  test('an empty list: nothing to count, nothing invented', () => {
    for (const f of [approvalsFigures(null, NOW), approvalsFigures([], NOW, 'auteur')]) {
      expect(f).toMatchObject({ toDecide: 0, next: null, mine: 0, median: null, failed: 0, capped: false });
      expect(f.decided).toEqual({ executed: 0, refused: 0, withdrawn: 0, failed: 0, total: 0 });
      expect(f.medianCells).toEqual(Array(MEDIAN_DAYS).fill(null));
    }
  });
  test('the waiting ones: those to decide, the yours, the nearest deadline and its share of the 24 hours', () => {
    const f = approvalsFigures([req(1, { can_decide: true, expires: NOW + 6 * H }), req(2, { can_decide: true, author: 'moi', expires: NOW + 12 * H }), req(3, { author: 'moi' })], NOW, 'moi');
    expect(f.toDecide).toBe(2);
    expect(f.mine).toBe(2);
    expect(f.next).toEqual({ id: 1, left: 6 * H, share: 25 });
  });
  test('a deadline past is negative and its share is 0; a request without deadline has none', () => {
    expect(approvalsFigures([req(1, { expires: NOW - H })], NOW).next).toEqual({ id: 1, left: -H, share: 0 });
    expect(approvalsFigures([req(1, { expires: 0 }), req(2, { expires: 0 })], NOW).next).toBeNull();
  });
  test('no decision over 24 hours: a zero everywhere, no median', () => {
    const f = approvalsFigures([done(1, 'executed', 30 * H, H), req(2)], NOW);
    expect(f.decided.total).toBe(0);
    expect(f.median).not.toBeNull();
    expect(f.medianCells.filter((c) => c !== null)).toHaveLength(1);
  });
  test('a single decision is its own median, and it is by issue', () => {
    const f = approvalsFigures([done(1, 'refused', 2 * H, 3 * H)], NOW);
    expect(f.decided).toEqual({ executed: 0, refused: 1, withdrawn: 0, failed: 0, total: 1 });
    expect(f.median).toBe(3 * H);
    expect(f.medianCells[MEDIAN_DAYS - 1]).toBe(3 * H);
  });
  test('the median of an even count is the middle of the two, and a withdrawal or an expiry is no delay of decision', () => {
    const f = approvalsFigures([done(1, 'executed', H, H), done(2, 'executed', H, 3 * H), done(3, 'withdrawn', H, 20 * H), req(4, { state: 'expired', decided: undefined })], NOW);
    expect(f.median).toBe(2 * H);
    expect(f.decided).toMatchObject({ executed: 2, withdrawn: 1, total: 3 });
  });
  test('the failed ones, counted in all, and their issue in the decided', () => {
    const f = approvalsFigures([done(1, 'failed', 2 * H, H), done(2, 'failed', 40 * H, H), req(3)], NOW);
    expect(f.failed).toBe(2);
    expect(f.decided.failed).toBe(1);
  });
  test('a full page says the figures are of the last ones', () => {
    const page = Array.from({ length: APPROVALS_PAGE }, (_, i) => req(i + 1));
    expect(approvalsFigures(page, NOW).capped).toBe(true);
    expect(approvalsFigures(page.slice(1), NOW).capped).toBe(false);
  });
});
