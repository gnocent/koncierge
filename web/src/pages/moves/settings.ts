// The notches of the throttle as the column offers them: the marks of the guardrails, and the value in force even when it is none of them.
export const rateBlocks = (marks: number[], current: number): number[] => (marks.includes(current) ? marks : [...marks, current].sort((a, b) => a - b));
