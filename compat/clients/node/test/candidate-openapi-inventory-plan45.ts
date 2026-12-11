// Plan 45 operations and their x-source labels (docs/compat/plan-45-data-load.md).
const base = "/services/data/v65.0/sobjects";
export const plan45Sources: Record<string, string> = {
  [base + "/Attachment/{recordId}/Body"]: "observed",
  [base + "/ContentVersion/{recordId}/VersionData"]: "observed",
  [base + "/Attachment"]: "observed",
  [base + "/ContentVersion"]: "observed",
  [base + "/Attachment/describe"]: "observed",
  [base + "/Attachment/{recordId}"]: "observed",
  [base + "/ContentDocument/describe"]: "observed",
  [base + "/ContentDocument/{recordId}"]: "observed",
  [base + "/ContentVersion/describe"]: "observed",
  [base + "/ContentVersion/{recordId}"]: "observed",
  [base + "/ContentDocumentLink/describe"]: "observed",
  [base + "/ContentDocumentLink/{recordId}"]: "observed",
  [base + "/ContentDocumentLink"]: "observed",
};
export const plan45Expected = [
  [
    base + "/Attachment/{recordId}/Body",
    "get",
    "candidateDownloadAttachmentBody",
  ],
  [
    base + "/ContentVersion/{recordId}/VersionData",
    "get",
    "candidateDownloadContentVersionData",
  ],
  [base + "/Attachment", "post", "candidateCreateAttachment"],
  [base + "/ContentVersion", "post", "candidateCreateContentVersion"],
  [base + "/Attachment/describe", "get", "candidateDescribeAttachment"],
  [base + "/Attachment/{recordId}", "get", "candidateReadAttachment"],
  [base + "/Attachment/{recordId}", "patch", "candidateUpdateAttachment"],
  [base + "/Attachment/{recordId}", "delete", "candidateDeleteAttachment"],
  [
    base + "/ContentDocument/describe",
    "get",
    "candidateDescribeContentDocument",
  ],
  [base + "/ContentDocument/{recordId}", "get", "candidateReadContentDocument"],
  [
    base + "/ContentDocument/{recordId}",
    "patch",
    "candidateUpdateContentDocument",
  ],
  [
    base + "/ContentDocument/{recordId}",
    "delete",
    "candidateDeleteContentDocument",
  ],
  [base + "/ContentVersion/describe", "get", "candidateDescribeContentVersion"],
  [base + "/ContentVersion/{recordId}", "get", "candidateReadContentVersion"],
  [
    base + "/ContentVersion/{recordId}",
    "patch",
    "candidateUpdateContentVersion",
  ],
  [
    base + "/ContentVersion/{recordId}",
    "delete",
    "candidateDeleteContentVersion",
  ],
  [
    base + "/ContentDocumentLink/describe",
    "get",
    "candidateDescribeContentDocumentLink",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "get",
    "candidateReadContentDocumentLink",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "patch",
    "candidateUpdateContentDocumentLink",
  ],
  [
    base + "/ContentDocumentLink/{recordId}",
    "delete",
    "candidateDeleteContentDocumentLink",
  ],
  [base + "/ContentDocumentLink", "post", "candidateCreateContentDocumentLink"],
];
