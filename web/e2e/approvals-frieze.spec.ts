import { test, expect } from '@playwright/test';
import { approvalsFrieze, urgencyOf, FRIEZE_HOURS } from '../src/lib/approvalsFrieze';
import type { ApprovalRequest } from '../src/lib/api/actions';

// v34 E3b.1: the requests for approval on a frieze of 48 hours, outside the browser (pure function, the instant is given).
const NOW = 10_000_000_000;
const H = 3_600_000;
const req = (id: number, askedAgo: number, expiresIn: number, o: Partial<ApprovalRequest> = {}): ApprovalRequest => ({
  id,
  cluster: 'approvals',
  kind: 'topic.delete',
  target: 'orders',
  destructive: false,
  author: 'ops',
  state: 'pending',
  created: NOW - askedAgo,
  expires: NOW + expiresIn,
  ...o,
});

test.describe('the requests on a frieze', () => {
  test('nothing: no bar', () => {
    expect(FRIEZE_HOURS).toBe(24);
    expect(approvalsFrieze(null, NOW)).toEqual([]);
    expect(approvalsFrieze([], NOW)).toEqual([]);
  });
  test('a request that waits goes from its asking to its deadline, now being the middle', () => {
    const [b] = approvalsFrieze([req(1, 6 * H, 18 * H)], NOW);
    expect(b).toMatchObject({ id: 1, open: true, noDeadline: false, outside: false, cutLeft: false, cutRight: false, urgency: '' });
    expect(b.left).toBeCloseTo(37.5, 6);
    expect(b.width).toBeCloseTo(50, 6);
    expect(b.endAt).toBeCloseTo(87.5, 6);
  });
  test('the urgency comes from the time left: under 6 hours warns, under 1 hour or past due is bad', () => {
    const u = (left: number) => approvalsFrieze([req(1, 2 * H, left)], NOW)[0].urgency;
    expect(u(10 * H)).toBe('');
    expect(u(5 * H)).toBe('warn');
    expect(u(30 * 60_000)).toBe('bad');
    expect(u(-H)).toBe('bad');
    expect(urgencyOf(req(1, H, 30 * 60_000, { state: 'executed' }), NOW)).toBe('');
  });
  test('a request expired before the window is a bar with no segment', () => {
    const [b] = approvalsFrieze([req(1, 60 * H, -40 * H, { state: 'expired' })], NOW);
    expect(b).toMatchObject({ outside: true, left: 0, width: 0, endAt: 0 });
  });
  test('a request that straddles the left edge is cut on the left', () => {
    const [b] = approvalsFrieze([req(1, 30 * H, -20 * H, { state: 'expired', decided: undefined })], NOW);
    expect(b).toMatchObject({ outside: false, cutLeft: true, cutRight: false, left: 0 });
    expect(b.width).toBeCloseTo((4 / 48) * 100, 6);
  });
  test('a request whose deadline is past the right edge is cut on the right', () => {
    const [b] = approvalsFrieze([req(1, 1 * H, 40 * H)], NOW);
    expect(b).toMatchObject({ cutRight: true, cutLeft: false });
    expect(b.left + b.width).toBeCloseTo(100, 6);
  });
  test('a closed request ends at its decision, a failed one too', () => {
    const lines = approvalsFrieze(
      [req(1, 10 * H, 18 * H, { state: 'executed', decided: NOW - 4 * H }), req(2, 8 * H, 18 * H, { state: 'failed', decided: NOW - 2 * H, destructive: true })],
      NOW,
    );
    expect(lines[0]).toMatchObject({ state: 'executed', open: false, end: NOW - 4 * H, urgency: '' });
    expect(lines[0].endAt).toBeCloseTo(((24 - 4) / 48) * 100, 6);
    expect(lines[1]).toMatchObject({ state: 'failed', open: false, destructive: true, end: NOW - 2 * H });
    expect(lines[1].endAt).toBeCloseTo(((24 - 2) / 48) * 100, 6);
  });
  test('a request that waits with no deadline stops at now', () => {
    const [b] = approvalsFrieze([req(1, 6 * H, 0, { expires: 0 })], NOW);
    expect(b).toMatchObject({ noDeadline: true, open: false, end: NOW, urgency: '', outside: false });
    expect(b.left + b.width).toBeCloseTo(50, 6);
  });
  test('a very short bar keeps a visible width, and the lines keep the order given', () => {
    const lines = approvalsFrieze([req(7, 1000, 1000), req(3, 2 * H, 3 * H)], NOW);
    expect(lines.map((l) => l.id)).toEqual([7, 3]);
    expect(lines[0].width).toBeGreaterThanOrEqual(0.6);
  });
});
