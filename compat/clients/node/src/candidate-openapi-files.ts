// Plan 45 file operations (docs/compat/plan-45-data-load.md): download of an
// Attachment Body and a ContentVersion VersionData, and the JSON create with a
// base64 body. All observed on the wire except the multipart refusal, which
// is a gap (G45-04, G45-17).
const base = "/services/data/v65.0/sobjects";
export const fileOperations = [
  [
    base + "/Attachment/{recordId}/Body",
    "get",
    "candidateDownloadAttachmentBody",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentVersion/{recordId}/VersionData",
    "get",
    "candidateDownloadContentVersionData",
    ["200"],
    "observed",
  ],
  [
    base + "/Attachment",
    "post",
    "candidateCreateAttachment",
    ["201"],
    "observed",
  ],
  [
    base + "/ContentVersion",
    "post",
    "candidateCreateContentVersion",
    ["201"],
    "observed",
  ],
  [
    base + "/Attachment/describe",
    "get",
    "candidateDescribeAttachment",
    ["200"],
    "observed",
  ],
  [
    base + "/Attachment/{recordId}",
    "get",
    "candidateReadAttachment",
    ["200"],
    "observed",
  ],
  [
    base + "/Attachment/{recordId}",
    "patch",
    "candidateUpdateAttachment",
    ["204"],
    "observed",
  ],
  [
    base + "/Attachment/{recordId}",
    "delete",
    "candidateDeleteAttachment",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentDocument/describe",
    "get",
    "candidateDescribeContentDocument",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentDocument/{recordId}",
    "get",
    "candidateReadContentDocument",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentDocument/{recordId}",
    "patch",
    "candidateUpdateContentDocument",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentDocument/{recordId}",
    "delete",
    "candidateDeleteContentDocument",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentVersion/describe",
    "get",
    "candidateDescribeContentVersion",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentVersion/{recordId}",
    "get",
    "candidateReadContentVersion",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentVersion/{recordId}",
    "patch",
    "candidateUpdateContentVersion",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentVersion/{recordId}",
    "delete",
    "candidateDeleteContentVersion",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentDocumentLink/describe",
    "get",
    "candidateDescribeContentDocumentLink",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "get",
    "candidateReadContentDocumentLink",
    ["200"],
    "observed",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "patch",
    "candidateUpdateContentDocumentLink",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "delete",
    "candidateDeleteContentDocumentLink",
    ["204"],
    "observed",
  ],
  [
    base + "/ContentDocumentLink",
    "post",
    "candidateCreateContentDocumentLink",
    ["201"],
    "observed",
  ],
] as const;

/** True when the operation is a file one; throws when it breaks policy. */
export function filePolicy(
  path: string,
  id: string,
  operation: Record<string, any>,
): boolean {
  const found = fileOperations.find(([p, , i]) => p === path && i === id);
  if (!found) return false;
  if (
    operation["x-source"] !== found[4] ||
    operation.security !== undefined ||
    !operation.responses["403"]
  )
    throw 0;
  return true;
}
