// Only caller-owned labels reach stderr. HTTP/auth error contents stay private.
export async function withOpportunityDiagnostics<T>(
  context: { step: string; check: string },
  perform: () => Promise<T>,
  report: (message: string) => void = console.error,
  label = "Opportunity",
): Promise<T> {
  try {
    return await perform();
  } catch (error) {
    report(`${label} check failed: ${context.step} ${context.check}`);
    throw error;
  }
}

// Successful cleanup must not replace the label of a pending proof failure.
// If cleanup throws, leave its label in place for the outer diagnostic boundary.
export async function withOpportunityCleanup<T>(
  context: { step: string; check: string },
  check: string,
  perform: () => Promise<T>,
): Promise<T> {
  const previous = { ...context };
  context.check = check;
  const result = await perform();
  Object.assign(context, previous);
  return result;
}
