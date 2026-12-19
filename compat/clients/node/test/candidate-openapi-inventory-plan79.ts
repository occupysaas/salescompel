// Plan 79 email templates: EmailTemplate is read-only, so it has describe
// and read by ID only (D79-07, G79-06). Its x-source lists the Object
// Reference pages (S3 in docs/compat/plan-79-email-templates.md).
const object = "/services/data/v65.0/sobjects/EmailTemplate";
export const plan79Expected = [
  [object + "/describe", "get", "candidateDescribeEmailTemplate"],
  [object + "/{recordId}", "get", "candidateReadEmailTemplate"],
];
