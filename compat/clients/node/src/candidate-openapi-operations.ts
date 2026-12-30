import { analyticsOperations } from "./candidate-openapi-reports.ts";
import { bulkOperations } from "./candidate-openapi-bulk.ts";
import { bulk1Operations } from "./candidate-openapi-bulk1.ts";
import { compositeGraphOperations } from "./candidate-openapi-composite-graph.ts";
import { fileOperations } from "./candidate-openapi-files.ts";
import { lifecycleOperations } from "./candidate-openapi-lifecycle.ts";
import { listViewOperations } from "./candidate-openapi-listviews.ts";
import { validationRuleOperations } from "./candidate-openapi-validation-rules.ts";
import { rollupOperations } from "./candidate-openapi-rollups.ts";
import { defaultValueOperations } from "./candidate-openapi-default-values.ts";
import { deliverabilityOperations } from "./candidate-openapi-email-deliverability.ts";
import { flowOperations } from "./candidate-openapi-flows.ts";
import { assignmentRuleOperations } from "./candidate-openapi-assignment-rules.ts";
import { territoryOperations } from "./candidate-openapi-territories.ts";
import { approvalOperations } from "./candidate-openapi-approvals.ts";
import { credentialOperations } from "./candidate-openapi-credentials.ts";
import { externalServiceOperations } from "./candidate-openapi-external-services.ts";
import { outboundOperations } from "./candidate-openapi-outbound-messages.ts";
import { workflowRuleOperations } from "./candidate-openapi-workflow-rules.ts";
import { uiApiServedOperations } from "./candidate-openapi-ui-api.ts";
import { graphqlOperations } from "./candidate-openapi-graphql.ts";
import {
  layoutOperations,
  leadConvertOperation,
  leadPermissionsOperation,
  metadataOperations,
  sessionOperations,
} from "./candidate-openapi-shell.ts";

// Inventory guard for this bounded delivery; schemas remain in the YAML source.
const base = "/services/data/v65.0";
export const candidateOperations: readonly (readonly [
  string,
  string,
  string,
  readonly string[],
])[] = [
  [
    "/services/data/v65.0/composite/tree/{sObject}",
    "post",
    "candidateCompositeTree",
    ["201"],
  ],
  ...layoutOperations,
  ...bulkOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...bulk1Operations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...fileOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...lifecycleOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...metadataOperations,
  leadConvertOperation,
  leadPermissionsOperation,
  ...listViewOperations,
  ...analyticsOperations,
  ...validationRuleOperations,
  ...rollupOperations,
  ...defaultValueOperations,
  ...flowOperations,
  ...deliverabilityOperations,
  ...assignmentRuleOperations,
  ...territoryOperations,
  ...approvalOperations,
  ...credentialOperations,
  ...externalServiceOperations,
  ...outboundOperations,
  ...workflowRuleOperations,
  ...uiApiServedOperations,
  ...graphqlOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...sessionOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  [
    "/services/oauth2/authorize",
    "get",
    "candidateOAuthAuthorizeForm",
    ["200", "302"],
  ],
  [
    "/services/oauth2/authorize",
    "post",
    "candidateOAuthAuthorizeSubmit",
    ["200", "303"],
  ],
  ["/services/oauth2/token", "post", "candidateOAuthToken", ["200"]],
  ["/services/oauth2/revoke", "post", "candidateOAuthRevoke", ["200"]],
  ["/services/oauth2/introspect", "post", "candidateOAuthIntrospect", ["200"]],
  [
    "/.well-known/openid-configuration",
    "get",
    "candidateOAuthDiscovery",
    ["200"],
  ],
  ["/id/{orgId}/{userId}", "get", "candidateOAuthIdentity", ["200"]],
  [base + "/composite", "post", "candidateCompositeAtomic", ["200"]],
  ...compositeGraphOperations.map(
    ([p, m, id, statuses]) => [p, m, id, statuses] as const,
  ),
  ...(
    [
      ["/composite/sobjects", "post", "candidateCollectionsCreate"],
      ["/composite/sobjects", "patch", "candidateCollectionsUpdate"],
      ["/composite/sobjects", "delete", "candidateCollectionsDelete"],
      ["/composite/sobjects/{object}", "get", "candidateCollectionsRetrieve"],
      [
        "/composite/sobjects/{object}",
        "post",
        "candidateCollectionsRetrievePost",
      ],
      [
        "/composite/sobjects/Account/Compat_Key__c",
        "patch",
        "candidateCollectionsUpsertAccount",
      ],
    ] as const
  ).map(([p, m, id]) => [base + p, m, id, ["200"]] as const),
  ["/services/data", "get", "candidateVersions", ["200"]],
  [base, "get", "candidateResources", ["200"]],
  [base + "/search", "get", "candidateSearch", ["200"]],
  [base + "/recent", "get", "candidateRecent", ["200"]],
  [
    base + "/parameterizedSearch",
    "get",
    "candidateParameterizedSearch",
    ["200"],
  ],
  ["/services/oauth2/userinfo", "get", "candidateUserInfo", ["200"]],
  ...["51", "65"].map(
    (v) =>
      [
        `/services/data/v${v}.0/sobjects/User/{userId}`,
        "get",
        `candidateOwnUser${v}`,
        ["200"],
      ] as const,
  ),
  [base + "/sobjects", "get", "candidateDescribeGlobal", ["200"]],
  [
    base + "/sobjects/Organization/describe",
    "get",
    "candidateDescribeOrganization",
    ["200"],
  ],
  [
    base + "/sobjects/Organization/{recordId}",
    "get",
    "candidateReadOrganization",
    ["200"],
  ],
  [base + "/sobjects/User/describe", "get", "candidateDescribeUser", ["200"]],
  [base + "/sobjects/User", "post", "candidateCreateUser", ["201"]],
  [
    base + "/sobjects/Profile/describe",
    "get",
    "candidateDescribeProfile",
    ["200"],
  ],
  [
    base + "/sobjects/Profile/{recordId}",
    "get",
    "candidateReadProfile",
    ["200"],
  ],
  [
    base + "/sobjects/RecordType/describe",
    "get",
    "candidateDescribeRecordType",
    ["200"],
  ],
  [
    base + "/sobjects/RecordType/{recordId}",
    "get",
    "candidateReadRecordType",
    ["200"],
  ],
  [
    base + "/sobjects/PermissionSet/describe",
    "get",
    "candidateDescribePermissionSet",
    ["200"],
  ],
  [
    base + "/sobjects/PermissionSet",
    "post",
    "candidateCreatePermissionSet",
    ["201"],
  ],
  [
    base + "/sobjects/PermissionSet/{recordId}",
    "get",
    "candidateReadPermissionSet",
    ["200"],
  ],
  [
    base + "/sobjects/PermissionSet/{recordId}",
    "patch",
    "candidateUpdatePermissionSet",
    ["204"],
  ],
  [
    base + "/sobjects/PermissionSet/{recordId}",
    "delete",
    "candidateDeletePermissionSet",
    ["204"],
  ],
  [
    base + "/sobjects/ObjectPermissions/describe",
    "get",
    "candidateDescribeObjectPermissions",
    ["200"],
  ],
  [
    base + "/sobjects/ObjectPermissions",
    "post",
    "candidateCreateObjectPermissions",
    ["201"],
  ],
  [
    base + "/sobjects/ObjectPermissions/{recordId}",
    "get",
    "candidateReadObjectPermissions",
    ["200"],
  ],
  [
    base + "/sobjects/ObjectPermissions/{recordId}",
    "patch",
    "candidateUpdateObjectPermissions",
    ["204"],
  ],
  [
    base + "/sobjects/ObjectPermissions/{recordId}",
    "delete",
    "candidateDeleteObjectPermissions",
    ["204"],
  ],
  [
    base + "/sobjects/FieldPermissions/describe",
    "get",
    "candidateDescribeFieldPermissions",
    ["200"],
  ],
  [
    base + "/sobjects/FieldPermissions",
    "post",
    "candidateCreateFieldPermissions",
    ["201"],
  ],
  [
    base + "/sobjects/FieldPermissions/{recordId}",
    "get",
    "candidateReadFieldPermissions",
    ["200"],
  ],
  [
    base + "/sobjects/FieldPermissions/{recordId}",
    "patch",
    "candidateUpdateFieldPermissions",
    ["204"],
  ],
  [
    base + "/sobjects/FieldPermissions/{recordId}",
    "delete",
    "candidateDeleteFieldPermissions",
    ["204"],
  ],
  [
    base + "/sobjects/PermissionSetAssignment/describe",
    "get",
    "candidateDescribePermissionSetAssignment",
    ["200"],
  ],
  [
    base + "/sobjects/PermissionSetAssignment",
    "post",
    "candidateCreatePermissionSetAssignment",
    ["201"],
  ],
  [
    base + "/sobjects/PermissionSetAssignment/{recordId}",
    "get",
    "candidateReadPermissionSetAssignment",
    ["200"],
  ],
  [
    base + "/sobjects/PermissionSetAssignment/{recordId}",
    "delete",
    "candidateDeletePermissionSetAssignment",
    ["204"],
  ],
  // Plan 34 sharing objects: describe, create, read, then update/delete as
  // each object allows.
  ...(
    [
      ["UserRole", true, true],
      ["Group", true, true],
      ["GroupMember", false, true],
      ["AccountShare", true, true],
      ["ContactShare", true, true],
    ] as const
  ).flatMap(([o, update, remove]) => [
    [
      base + "/sobjects/" + o + "/describe",
      "get",
      "candidateDescribe" + o,
      ["200"],
    ] as const,
    [base + "/sobjects/" + o, "post", "candidateCreate" + o, ["201"]] as const,
    [
      base + "/sobjects/" + o + "/{recordId}",
      "get",
      "candidateRead" + o,
      ["200"],
    ] as const,
    ...(update
      ? [
          [
            base + "/sobjects/" + o + "/{recordId}",
            "patch",
            "candidateUpdate" + o,
            ["204"],
          ] as const,
        ]
      : []),
    ...(remove
      ? [
          [
            base + "/sobjects/" + o + "/{recordId}",
            "delete",
            "candidateDelete" + o,
            ["204"],
          ] as const,
        ]
      : []),
  ]),
  [base + "/sobjects/User/{userId}", "patch", "candidateUpdateUser", ["204"]],
  [
    base + "/candidate/sobjects/{object}/storedFields",
    "get",
    "candidateStoredFields",
    ["200"],
  ],
  [
    base + "/sobjects/{object}/describe",
    "get",
    "candidateDescribeDynamic",
    ["200"],
  ],
  [base + "/sobjects/{object}", "post", "candidateCreateDynamic", ["201"]],
  [
    base + "/sobjects/{object}/{recordId}",
    "get",
    "candidateReadDynamic",
    ["200"],
  ],
  [
    base + "/sobjects/{object}/{recordId}",
    "patch",
    "candidateUpdateDynamic",
    ["204"],
  ],
  [
    base + "/sobjects/{object}/{recordId}",
    "delete",
    "candidateDeleteDynamic",
    ["204"],
  ],
  ...[
    "Account",
    "Contact",
    "Opportunity",
    "Lead",
    "OpportunityContactRole",
    "OpportunityShare",
    "Product2",
    "Pricebook2",
    "PricebookEntry",
    "OpportunityLineItem",
    "Task",
    "Event",
    "Note",
    "EmailMessage",
    "EmailMessageRelation",
    "Campaign",
    "CampaignMemberStatus",
    "CampaignMember",
    "Quote",
    "QuoteLineItem",
  ].flatMap((o) => [
    [
      base + `/sobjects/${o}/describe`,
      "get",
      `candidateDescribe${o}`,
      ["200"],
    ] as const,
    [base + `/sobjects/${o}`, "post", `candidateCreate${o}`, ["201"]] as const,
    [
      base + `/sobjects/${o}/{recordId}`,
      "get",
      `candidateRead${o}`,
      ["200"],
    ] as const,
    [
      base + `/sobjects/${o}/{recordId}`,
      "patch",
      `candidateUpdate${o}`,
      ["204"],
    ] as const,
    [
      base + `/sobjects/${o}/{recordId}`,
      "delete",
      `candidateDelete${o}`,
      ["204"],
    ] as const,
  ]),
  // Plan 38 system-written history and fixed stages expose reads only, as
  // do Plan 79's email templates (written by Metadata API deploys).
  ...[
    "OpportunityHistory",
    "OpportunityStage",
    "LeadStatus",
    "AssignmentRule",
    "EmailTemplate",
  ].flatMap((o) => [
    [
      base + `/sobjects/${o}/describe`,
      "get",
      `candidateDescribe${o}`,
      ["200"],
    ] as const,
    [
      base + `/sobjects/${o}/{recordId}`,
      "get",
      `candidateRead${o}`,
      ["200"],
    ] as const,
  ]),
  [
    base + "/sobjects/Account/Compat_Key__c/{externalId}",
    "patch",
    "candidateUpsertAccount",
    ["200", "201"],
  ],
  [base + "/query", "get", "candidateQuery", ["200"]],
  [base + "/query/{locator}", "get", "candidateQueryMore", ["200"]],
  [base + "/openapi.yaml", "get", "candidateOpenAPI", ["200"]],
  [base + "/actions/custom", "get", "candidateActionsCustom", ["200"]],
  [base + "/actions/custom/flow", "get", "candidateFlowActions", ["200"]],
  [
    base + "/actions/custom/flow/{name}",
    "get",
    "candidateDescribeFlowAction",
    ["200"],
  ],
  [
    base + "/actions/custom/flow/{name}",
    "post",
    "candidateInvokeFlowAction",
    ["200"],
  ],
  [base + "/actions", "get", "candidateActionsIndex", ["200"]],
  [base + "/actions/standard", "get", "candidateActionsStandard", ["200"]],
  [
    base + "/actions/standard/emailSimple",
    "get",
    "candidateDescribeEmailSimple",
    ["200"],
  ],
  [
    base + "/actions/standard/emailSimple",
    "post",
    "candidateInvokeEmailSimple",
    ["200"],
  ],
  [
    base + "/candidate/email/settings",
    "get",
    "candidateEmailSettings",
    ["200"],
  ],
];
