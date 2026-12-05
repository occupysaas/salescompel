// Each ledger holds only records created by a single conversion principal.
export type LeadFixtures = [object: string, id: string][];
export async function removeLeadFixtures(
  fixtures: LeadFixtures,
  principal: string,
  remove: (object: string, id: string) => Promise<unknown>,
) {
  const failures = [];
  for (const [object, id] of [...fixtures].reverse()) {
    try {
      await remove(object, id);
    } catch (cause) {
      failures.push(
        new Error(`Lead cleanup: ${principal} ${object}`, { cause }),
      );
    }
  }
  if (failures.length)
    throw new AggregateError(failures, "Lead cleanup failed");
}
