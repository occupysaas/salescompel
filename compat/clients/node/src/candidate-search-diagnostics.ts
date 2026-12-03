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
