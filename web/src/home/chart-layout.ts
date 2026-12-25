import type { Point } from './home-shape.ts';

/** Each bar's length in percent of the largest. A negative value has no length: its text and the table show it. */
export function shares(points: Point[]): number[] {
  const largest = Math.max(0, ...points.map(p => p.value));
  return points.map(p => largest > 0 ? Math.max(0, p.value) / largest * 100 : 0);
}
/** Whether there is nothing to draw. Deals without an amount add up to zero but are still counted. */
export const isEmpty = (points: Point[]): boolean => points.every(p => !p.value && !p.count);
