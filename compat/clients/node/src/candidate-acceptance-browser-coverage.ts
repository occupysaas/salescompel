export const connectedBrowserCoverage = [
  "list view sharing journey",
  "search keyboard and recent journey",
  "lead conversion journey",
  "report builder and dashboard journey",
  "opportunity journey en_US",
  "opportunity journey iw",
  "opportunity read-only path",
  "application starts light when the browser prefers dark",
  "application Save hover contrast light",
  "application Save hover contrast dark",
  "application works with blocked storage",
  ...["en_US", "iw"].flatMap((locale) => [
    `application narrow navigation ${locale}`,
    `application long text ${locale}`,
  ]),
  "connected/dynamic-restricted",
  ...["en_US", "fr", "de", "pt_BR", "iw"].map(
    (locale) => `application journey ${locale}`,
  ),
  "field hidden by field-level security never renders",
  "hidden record matches unknown id",
  "session ends when the user is deactivated",
  "custom object works without a stored layout",
  "connected/dynamic-schema",
  "connected/dynamic-isolation",
  "connected/dynamic-stale-response",
  "connected/field-types-edit",
  "connected/field-types-stored",
  "connected/field-types-locale",
  "connected/admin",
  "invalid session displays an error without entering records",
  "connected/restricted",
  "connected/other-tenant",
  "connected/locales",
  "connected/token-boundary",
  "a failed refresh after save cannot leave a stale actionable record",
  "a failed refresh after delete cannot leave a stale actionable record",
];

// Historical gate name retained for report consumers; now checks the live app frame.
export const previewBrowserCoverage = [
  "record sections, related links, dialog focus trap, cancellation, deletion and shared 404",
  "layout forms, field errors and focus, dirty navigation including reuse, cancel, save and beforeunload",
  ...["light", "dark"].flatMap((theme) =>
    ["en_US", "iw"].flatMap((language) =>
      [
        "home",
        "list",
        "record",
        "form",
        "edit",
        "related",
        "signed-out",
        "not-found",
      ].map((page) => `${page}: ${theme}, ${language}`),
    ),
  ),
];
