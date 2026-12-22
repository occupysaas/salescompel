/** The most people one list email may go to (D80-16). */
export const LIST_EMAIL_MAX = 200;

/** The rows chosen in a list view, in the order they were chosen, never more than `max`. */
export class ListSelection {
  ids: string[] = [];
  readonly max: number;
  constructor(max = LIST_EMAIL_MAX) { this.max = max; }
  has(id: string): boolean { return this.ids.includes(id); }
  get count(): number { return this.ids.length; }
  get full(): boolean { return this.ids.length >= this.max; }
  /** Adds or removes one ID. Adding is refused when the selection is full; then it returns false. */
  toggle(id: string): boolean {
    const at = this.ids.indexOf(id);
    if (at >= 0) { this.ids.splice(at, 1); return true; }
    if (this.full) return false;
    this.ids.push(id);
    return true;
  }
  /** Adds the IDs not yet chosen, in the given order, until full. Returns how many could not be added. */
  selectAll(ids: string[]): number {
    let left = 0;
    for (const id of ids) {
      if (this.has(id)) continue;
      if (this.full) { left++; continue; }
      this.ids.push(id);
    }
    return left;
  }
  unselectAll(ids: string[]): void {
    const drop = new Set(ids);
    this.ids = this.ids.filter(id => !drop.has(id));
  }
  clear(): void { this.ids = []; }
}
