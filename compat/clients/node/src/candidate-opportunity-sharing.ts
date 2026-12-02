// The AccountShare API requires private Account OWD (D34-08). Restore every
// resource in order even when setup, a proof, or an earlier restore fails.
export async function withOpportunitySharing<T>(
  setDefault: (
    object: "Account" | "Opportunity",
    access: "None" | "Edit",
  ) => Promise<unknown>,
  perform: () => Promise<T>,
  removeShares: () => Promise<unknown>,
  removeRoles: () => Promise<unknown>,
): Promise<T> {
  try {
    await setDefault("Account", "None");
    await setDefault("Opportunity", "None");
    return await perform();
  } finally {
    try {
      await removeShares();
    } finally {
      try {
        await removeRoles();
      } finally {
        try {
          await setDefault("Opportunity", "Edit");
        } finally {
          await setDefault("Account", "Edit");
        }
      }
    }
  }
}
