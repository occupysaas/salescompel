// Fixed labels only: diagnostics must never include credentials or API bodies.
export async function searchCleanup<T>(
  step: "restore-field-permission" | "restore-account-default",
  action: () => Promise<T>,
  report: (message: string) => void = console.error,
): Promise<T> {
  try {
    return await action();
  } catch (error) {
    report(`Search cleanup failed: ${step}`);
    throw error;
  }
}

// AccessEdit is the seeded Account default and SetDefaultAccess's internal
// vocabulary; Salesforce's ReadWrite share vocabulary is not accepted here.
export function restoreSearchAccountDefault(
  setDefault: (access: string) => Promise<unknown>,
) {
  return searchCleanup("restore-account-default", () => setDefault("Edit"));
}
