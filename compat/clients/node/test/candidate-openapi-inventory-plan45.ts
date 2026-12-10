// Plan 45 operations and their x-source labels (docs/compat/plan-45-data-load.md).
const base = "/services/data/v65.0/sobjects";
export const plan45Sources: Record<string, string> = {
  [base + "/Attachment/{recordId}/Body"]: "observed",
  [base + "/ContentVersion/{recordId}/VersionData"]: "observed",
  [base + "/Attachment"]: "observed",
  [base + "/ContentVersion"]: "observed",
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
];
