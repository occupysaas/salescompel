import {
  approvalSource,
  candidateApprovalOperation,
} from "./candidate-openapi-approvals.ts";
import {
  candidateCredentialOperation,
  credentialSource,
} from "./candidate-openapi-credentials.ts";
import {
  candidateExternalServiceOperation,
  externalServiceSource,
} from "./candidate-openapi-external-services.ts";
import {
  candidateOutboundOperation,
  outboundSource,
} from "./candidate-openapi-outbound-messages.ts";
import { candidateAnalyticsSource } from "./candidate-openapi-reports.ts";
import { candidateListViewSource } from "./candidate-openapi-listviews.ts";
import { filePolicy } from "./candidate-openapi-files.ts";
import { bulkPolicy } from "./candidate-openapi-bulk.ts";
import { compositeGraphPolicy } from "./candidate-openapi-composite-graph.ts";
import { lifecyclePolicy } from "./candidate-openapi-lifecycle.ts";
import { candidateValidationRuleSource } from "./candidate-openapi-validation-rules.ts";
import { candidateRollupSource } from "./candidate-openapi-rollups.ts";
import { candidateDefaultValueSource } from "./candidate-openapi-default-values.ts";
import {
  deliverabilitySource,
  isDeliverabilityOperation,
} from "./candidate-openapi-email-deliverability.ts";
import { candidateFlowSource } from "./candidate-openapi-flows.ts";
import { candidateAssignmentRuleSource } from "./candidate-openapi-assignment-rules.ts";
import { candidateTerritorySource } from "./candidate-openapi-territories.ts";
import { candidateWorkflowRuleSource } from "./candidate-openapi-workflow-rules.ts";
import { isUiApiOperation, uiApiSource } from "./candidate-openapi-ui-api.ts";
import {
  isUiApiListOperation,
  uiApiListSource,
} from "./candidate-openapi-ui-api-lists.ts";
import { candidateGraphQLSource } from "./candidate-openapi-graphql.ts";
// Candidate browser sessions have cookie/header authentication and are outside
// the Salesforce compatibility traffic model. Only these declared paths may
// use the extension marker; it cannot exempt arbitrary public API operations.
export const sessionOperations = [
  ["/candidate/session/start", "get", "candidateSessionStart", ["302"], []],
  [
    "/candidate/session/callback",
    "get",
    "candidateSessionCallback",
    ["302"],
    [],
  ],
  // A sign-in provider sends the person back here (Plan 124).
  [
    "/services/authcallback/{name}",
    "get",
    "candidateSignInCallback",
    ["200", "302"],
    [],
  ],
  [
    "/candidate/session/token",
    "post",
    "candidateSessionToken",
    ["200"],
    [{ browserSession: [] }],
  ],
  [
    "/candidate/session/logout",
    "post",
    "candidateSessionLogout",
    ["204"],
    [{ browserSession: [] }, {}],
  ],
] as const;

export const layoutOperations = [
  [
    "/services/data/v65.0/sobjects/{object}/describe/layouts",
    "get",
    "candidateDescribeLayouts",
    ["200"],
  ],
  [
    "/services/data/v65.0/sobjects/{object}/describe/layouts/{recordTypeId}",
    "get",
    "candidateDescribeLayoutRecordType",
    ["200"],
  ],
] as const;

export function compatibilityPaths(paths: Record<string, any>) {
  return Object.fromEntries(
    Object.entries(paths).filter(([path, item]) => {
      const session = sessionOperations.find(([p]) => p === path);
      if (!session) {
        if (Object.hasOwn(item, "x-candidate-extension"))
          throw new Error("candidate-openapi-extension");
        return true;
      }
      const [, method, id, statuses, security] = session;
      const op = item[method];
      if (
        item["x-candidate-extension"] !== true ||
        Object.keys(item).some(
          (key) => key !== "x-candidate-extension" && key !== method,
        ) ||
        op?.operationId !== id ||
        JSON.stringify(op.security) !== JSON.stringify(security) ||
        statuses.some((status) => !op.responses?.[status]) ||
        Object.hasOwn(op, "x-source")
      )
        throw new Error("candidate-openapi-extension");
      return false;
    }),
  );
}

// Plan 35 Metadata API. The SOAP session is a SessionHeader value in the
// body, so that operation declares no security and faults are HTTP 500.
export const metadataOperations = [
  ["/services/Soap/m/65.0", "post", "candidateMetadataSoap", ["200"]],
  [
    "/services/data/v65.0/metadata/deployRequest",
    "post",
    "candidateDeployRequestCreate",
    ["201", "413"],
  ],
  [
    "/services/data/v65.0/metadata/deployRequest/{id}",
    "get",
    "candidateDeployRequestStatus",
    ["200"],
  ],
] as const;

export const leadPermissionsOperation = [
  "/services/data/v65.0/candidate/leads/permissions",
  "get",
  "candidateLeadPermissions",
  ["200"],
] as const;

export const leadConvertOperation = [
  "/services/data/v65.0/candidate/leads/{id}/convert",
  "post",
  "candidateConvertLead",
  ["200"],
] as const;

export function operationPolicy(
  path: string,
  operation: Record<string, any>,
  sourceUrls: ReadonlySet<string>,
) {
  if (sessionOperations.some(([p]) => p === path)) return;
  const id = operation.operationId as string;
  if (lifecyclePolicy(path, id, operation)) return;
  if (bulkPolicy(path, id, operation)) return;
  if (compositeGraphPolicy(path, id, operation)) return;
  if (filePolicy(path, id, operation)) return;
  const metadata = metadataOperations.find(
    ([p, , i]) => p === path && i === id,
  );
  if (metadata) {
    const soap = path === metadataOperations[0][0];
    if (
      operation["x-source"] !== (soap ? "documented" : "observed") ||
      JSON.stringify(operation.security) !== (soap ? "[]" : undefined) ||
      (!soap && !operation.responses["403"])
    )
      throw 0;
    return;
  }
  if (
    id.startsWith("candidateOAuth") && id !== "candidateOAuthIdentity"
      ? JSON.stringify(operation.security) !== "[]"
      : operation.security !== undefined
  )
    throw 0;
  if (operation.security === undefined && !operation.responses["403"]) throw 0;
  const source = operation["x-source"];
  if (
    path === "/services/data/v65.0/composite/tree/{sObject}" &&
    id === "candidateCompositeTree"
  ) {
    if (
      JSON.stringify(source) !==
        JSON.stringify(["t1", "t2", "t3", "t4", "t5"]) ||
      !source.every((key: string) => sourceUrls.has(key))
    )
      throw 0;
    return;
  }
  if (
    candidateListViewSource(path, id) ||
    candidateAnalyticsSource(path, id) ||
    candidateValidationRuleSource(path, id) ||
    candidateRollupSource(path, id) ||
    candidateDefaultValueSource(path, id) ||
    candidateFlowSource(path, id) ||
    candidateAssignmentRuleSource(path, id) ||
    candidateTerritorySource(path, id) ||
    candidateWorkflowRuleSource(path, id) ||
    candidateGraphQLSource(path, id) ||
    (path === leadConvertOperation[0] && id === leadConvertOperation[2]) ||
    (path === leadPermissionsOperation[0] && id === leadPermissionsOperation[2])
  ) {
    if (source !== "candidate") throw 0;
  } else if (isDeliverabilityOperation(path, id)) {
    if (source !== deliverabilitySource) throw 0;
  } else if (isUiApiOperation(path, id)) {
    if (source !== uiApiSource) throw 0;
  } else if (isUiApiListOperation(path, id)) {
    if (source !== uiApiListSource) throw 0;
  } else if (candidateApprovalOperation(path, id)) {
    if (source !== approvalSource) throw 0;
  } else if (candidateCredentialOperation(path, id)) {
    if (source !== credentialSource) throw 0;
  } else if (candidateExternalServiceOperation(path, id)) {
    if (source !== externalServiceSource) throw 0;
  } else if (candidateOutboundOperation(path, id)) {
    if (source !== outboundSource) throw 0;
  } else if (path.startsWith("/services/data/v65.0/actions/custom")) {
    if (source !== "docs/compat/plan-67-flow-runtime.md") throw 0;
  } else if (
    /^\/services\/data\/v65\.0\/sobjects\/Quote(?:LineItem)?(?:\/describe|\/\{recordId\})?$/.test(
      path,
    )
  ) {
    if (source !== "documented") throw 0;
  } else if (
    /^\/services\/data\/v65\.0\/sobjects\/(?:Task|Event|Note)(?:\/describe|\/\{recordId\})?$/.test(
      path,
    )
  ) {
    if (source !== "docs/compat/plan-40-activities-notes.md") throw 0;
  } else if (
    /^\/services\/data\/v65\.0\/(?:sobjects\/EmailMessage(?:Relation)?(?:\/describe|\/\{recordId\})?|actions(?:\/standard(?:\/emailSimple)?)?|candidate\/email\/settings)$/.test(
      path,
    )
  ) {
    if (source !== "docs/compat/plan-52-activity-email.md") throw 0;
  } else if (
    /^\/services\/data\/v65\.0\/sobjects\/Campaign(?:Member(?:Status)?)?(?:\/describe|\/\{recordId\})?$/.test(
      path,
    )
  ) {
    if (source !== "observed") throw 0;
  } else if (layoutOperations.some(([p, , op]) => p === path && op === id)) {
    if (source !== "documented") throw 0;
  } else if (
    !Array.isArray(source) ||
    !source.length ||
    source.some(
      (url: unknown) =>
        typeof url !== "string" ||
        !url.startsWith("https://") ||
        !sourceUrls.has(url),
    )
  )
    throw 0;
}
