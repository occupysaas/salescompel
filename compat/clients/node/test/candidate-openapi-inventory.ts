export const expected = [
  [
    "/services/data/v65.0/candidate/leads/permissions",
    "get",
    "candidateLeadPermissions",
  ],
  [
    "/services/data/v65.0/candidate/leads/{id}/convert",
    "post",
    "candidateConvertLead",
  ],
  [
    "/services/data/v65.0/candidate/analytics/permissions",
    "get",
    "candidateAnalyticsPermissions",
  ],
  ["/services/data/v65.0/candidate/reports", "get", "candidateListReports"],
  ["/services/data/v65.0/candidate/reports", "post", "candidateCreateReport"],
  ["/services/data/v65.0/candidate/reports/{id}", "get", "candidateGetReport"],
  [
    "/services/data/v65.0/candidate/reports/{id}",
    "patch",
    "candidateUpdateReport",
  ],
  [
    "/services/data/v65.0/candidate/reports/{id}",
    "delete",
    "candidateDeleteReport",
  ],
  [
    "/services/data/v65.0/candidate/reports/{id}/run",
    "post",
    "candidateRunReport",
  ],
  [
    "/services/data/v65.0/candidate/dashboards",
    "get",
    "candidateListDashboards",
  ],
  [
    "/services/data/v65.0/candidate/dashboards",
    "post",
    "candidateCreateDashboard",
  ],
  [
    "/services/data/v65.0/candidate/dashboards/{id}",
    "get",
    "candidateGetDashboard",
  ],
  [
    "/services/data/v65.0/candidate/dashboards/{id}",
    "patch",
    "candidateUpdateDashboard",
  ],
  [
    "/services/data/v65.0/candidate/dashboards/{id}",
    "delete",
    "candidateDeleteDashboard",
  ],
  [
    "/services/data/v65.0/candidate/dashboards/{id}/run",
    "post",
    "candidateRunDashboard",
  ],
  [
    "/services/data/v65.0/candidate/reports/run",
    "post",
    "candidatePreviewReport",
  ],
  [
    "/services/data/v65.0/candidate/reports/fields",
    "get",
    "candidateReportFields",
  ],

  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews",
    "get",
    "candidateListViewDefinitions",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews/{id}",
    "get",
    "candidateListViewDefinition",
  ],
  ["/services/data/v65.0/recent", "get", "candidateRecent"],
  ["/services/data/v65.0/sobjects/{object}/listviews", "get", "listViews"],
  [
    "/services/data/v65.0/sobjects/{object}/listviews/{id}",
    "get",
    "getListView",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/listviews/{id}/describe",
    "get",
    "describeListView",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/listviews/{id}/results",
    "get",
    "listViewResults",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews",
    "post",
    "createListView",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews/{id}",
    "patch",
    "updateListView",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews/{id}",
    "delete",
    "deleteListView",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/listviews/{id}/soql",
    "get",
    "listViewSOQL",
  ],
  ["/candidate/session/start", "get", "candidateSessionStart"],
  ["/candidate/session/callback", "get", "candidateSessionCallback"],
  ["/candidate/session/token", "post", "candidateSessionToken"],
  ["/candidate/session/logout", "post", "candidateSessionLogout"],
  ["/services/Soap/m/65.0", "post", "candidateMetadataSoap"],
  [
    "/services/data/v65.0/metadata/deployRequest",
    "post",
    "candidateDeployRequestCreate",
  ],
  [
    "/services/data/v65.0/metadata/deployRequest/{id}",
    "get",
    "candidateDeployRequestStatus",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/describe/layouts",
    "get",
    "candidateDescribeLayouts",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/describe/layouts/{recordTypeId}",
    "get",
    "candidateDescribeLayoutRecordType",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/describe",
    "get",
    "candidateDescribeDynamic",
  ],
  ["/services/data/v65.0/sobjects/{object}", "post", "candidateCreateDynamic"],
  [
    "/services/data/v65.0/sobjects/{object}/{recordId}",
    "get",
    "candidateReadDynamic",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/{recordId}",
    "patch",
    "candidateUpdateDynamic",
  ],
  [
    "/services/data/v65.0/sobjects/{object}/{recordId}",
    "delete",
    "candidateDeleteDynamic",
  ],
  ["/services/oauth2/authorize", "get", "candidateOAuthAuthorizeForm"],
  ["/services/oauth2/authorize", "post", "candidateOAuthAuthorizeSubmit"],
  ["/services/oauth2/token", "post", "candidateOAuthToken"],
  ["/services/oauth2/revoke", "post", "candidateOAuthRevoke"],
  ["/services/oauth2/introspect", "post", "candidateOAuthIntrospect"],
  ["/.well-known/openid-configuration", "get", "candidateOAuthDiscovery"],
  ["/id/{orgId}/{userId}", "get", "candidateOAuthIdentity"],

  ["/services/data/v65.0/composite", "post", "candidateCompositeAtomic"],
  ["/services/data", "get", "candidateVersions"],
  ["/services/data/v65.0", "get", "candidateResources"],
  ["/services/data/v65.0/search", "get", "candidateSearch"],
  [
    "/services/data/v65.0/parameterizedSearch",
    "get",
    "candidateParameterizedSearch",
  ],
  ["/services/oauth2/userinfo", "get", "candidateUserInfo"],
  ["/services/data/v51.0/sobjects/User/{userId}", "get", "candidateOwnUser51"],
  ["/services/data/v65.0/sobjects/User/{userId}", "get", "candidateOwnUser65"],
  ["/services/data/v65.0/sobjects", "get", "candidateDescribeGlobal"],
  [
    "/services/data/v65.0/sobjects/Organization/describe",
    "get",
    "candidateDescribeOrganization",
  ],
  [
    "/services/data/v65.0/sobjects/Organization/{recordId}",
    "get",
    "candidateReadOrganization",
  ],
  [
    "/services/data/v65.0/sobjects/User/describe",
    "get",
    "candidateDescribeUser",
  ],
  ["/services/data/v65.0/sobjects/User", "post", "candidateCreateUser"],
  [
    "/services/data/v65.0/sobjects/Profile/describe",
    "get",
    "candidateDescribeProfile",
  ],
  [
    "/services/data/v65.0/sobjects/Profile/{recordId}",
    "get",
    "candidateReadProfile",
  ],
  [
    "/services/data/v65.0/sobjects/RecordType/describe",
    "get",
    "candidateDescribeRecordType",
  ],
  [
    "/services/data/v65.0/sobjects/RecordType/{recordId}",
    "get",
    "candidateReadRecordType",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSet/describe",
    "get",
    "candidateDescribePermissionSet",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSet",
    "post",
    "candidateCreatePermissionSet",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSet/{recordId}",
    "get",
    "candidateReadPermissionSet",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSet/{recordId}",
    "patch",
    "candidateUpdatePermissionSet",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSet/{recordId}",
    "delete",
    "candidateDeletePermissionSet",
  ],
  [
    "/services/data/v65.0/sobjects/ObjectPermissions/describe",
    "get",
    "candidateDescribeObjectPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/ObjectPermissions",
    "post",
    "candidateCreateObjectPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/ObjectPermissions/{recordId}",
    "get",
    "candidateReadObjectPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/ObjectPermissions/{recordId}",
    "patch",
    "candidateUpdateObjectPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/ObjectPermissions/{recordId}",
    "delete",
    "candidateDeleteObjectPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/FieldPermissions/describe",
    "get",
    "candidateDescribeFieldPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/FieldPermissions",
    "post",
    "candidateCreateFieldPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/FieldPermissions/{recordId}",
    "get",
    "candidateReadFieldPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/FieldPermissions/{recordId}",
    "patch",
    "candidateUpdateFieldPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/FieldPermissions/{recordId}",
    "delete",
    "candidateDeleteFieldPermissions",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSetAssignment/describe",
    "get",
    "candidateDescribePermissionSetAssignment",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSetAssignment",
    "post",
    "candidateCreatePermissionSetAssignment",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSetAssignment/{recordId}",
    "get",
    "candidateReadPermissionSetAssignment",
  ],
  [
    "/services/data/v65.0/sobjects/PermissionSetAssignment/{recordId}",
    "delete",
    "candidateDeletePermissionSetAssignment",
  ],
  // Plan 34 sharing objects.
  ...[
    ["UserRole", true, true],
    ["Group", true, true],
    ["GroupMember", false, true],
    ["AccountShare", true, true],
    ["ContactShare", true, true],
  ].flatMap(([o, update, remove]) => [
    [
      `/services/data/v65.0/sobjects/${o}/describe`,
      "get",
      `candidateDescribe${o}`,
    ],
    [`/services/data/v65.0/sobjects/${o}`, "post", `candidateCreate${o}`],
    [
      `/services/data/v65.0/sobjects/${o}/{recordId}`,
      "get",
      `candidateRead${o}`,
    ],
    ...(update
      ? [
          [
            `/services/data/v65.0/sobjects/${o}/{recordId}`,
            "patch",
            `candidateUpdate${o}`,
          ],
        ]
      : []),
    ...(remove
      ? [
          [
            `/services/data/v65.0/sobjects/${o}/{recordId}`,
            "delete",
            `candidateDelete${o}`,
          ],
        ]
      : []),
  ]),
  // Plans 38, 39 and 41: writable standard objects and two read-only objects.
  ...[
    "Opportunity",
    "OpportunityContactRole",
    "OpportunityShare",
    "OpportunityHistory",
    "OpportunityStage",
    "Lead",
    "LeadStatus",
    "Product2",
    "Pricebook2",
    "PricebookEntry",
    "OpportunityLineItem",
    "Campaign",
    "CampaignMemberStatus",
    "CampaignMember",
    "Quote",
    "QuoteLineItem",
  ].flatMap((o) => [
    [
      `/services/data/v65.0/sobjects/${o}/describe`,
      "get",
      `candidateDescribe${o}`,
    ],
    [
      `/services/data/v65.0/sobjects/${o}/{recordId}`,
      "get",
      `candidateRead${o}`,
    ],
    ...([
      "Opportunity",
      "OpportunityContactRole",
      "OpportunityShare",
      "Lead",
      "Product2",
      "Pricebook2",
      "PricebookEntry",
      "OpportunityLineItem",
      "Campaign",
      "CampaignMemberStatus",
      "CampaignMember",
      "Quote",
      "QuoteLineItem",
    ].includes(o)
      ? [
          [`/services/data/v65.0/sobjects/${o}`, "post", `candidateCreate${o}`],
          [
            `/services/data/v65.0/sobjects/${o}/{recordId}`,
            "patch",
            `candidateUpdate${o}`,
          ],
          [
            `/services/data/v65.0/sobjects/${o}/{recordId}`,
            "delete",
            `candidateDelete${o}`,
          ],
        ]
      : []),
  ]),
  [
    "/services/data/v65.0/sobjects/User/{userId}",
    "patch",
    "candidateUpdateUser",
  ],
  [
    "/services/data/v65.0/candidate/sobjects/{object}/storedFields",
    "get",
    "candidateStoredFields",
  ],
  [
    "/services/data/v65.0/sobjects/Account/describe",
    "get",
    "candidateDescribeAccount",
  ],
  [
    "/services/data/v65.0/sobjects/Contact/describe",
    "get",
    "candidateDescribeContact",
  ],
  ["/services/data/v65.0/sobjects/Account", "post", "candidateCreateAccount"],
  ["/services/data/v65.0/sobjects/Contact", "post", "candidateCreateContact"],
  [
    "/services/data/v65.0/sobjects/Account/{recordId}",
    "get",
    "candidateReadAccount",
  ],
  [
    "/services/data/v65.0/sobjects/Account/{recordId}",
    "patch",
    "candidateUpdateAccount",
  ],
  [
    "/services/data/v65.0/sobjects/Account/{recordId}",
    "delete",
    "candidateDeleteAccount",
  ],
  [
    "/services/data/v65.0/sobjects/Contact/{recordId}",
    "get",
    "candidateReadContact",
  ],
  [
    "/services/data/v65.0/sobjects/Contact/{recordId}",
    "patch",
    "candidateUpdateContact",
  ],
  [
    "/services/data/v65.0/sobjects/Contact/{recordId}",
    "delete",
    "candidateDeleteContact",
  ],
  [
    "/services/data/v65.0/sobjects/Account/Compat_Key__c/{externalId}",
    "patch",
    "candidateUpsertAccount",
  ],
  [
    "/services/data/v65.0/composite/sobjects",
    "post",
    "candidateCollectionsCreate",
  ],
  [
    "/services/data/v65.0/composite/sobjects",
    "patch",
    "candidateCollectionsUpdate",
  ],
  [
    "/services/data/v65.0/composite/sobjects",
    "delete",
    "candidateCollectionsDelete",
  ],
  [
    "/services/data/v65.0/composite/sobjects/{object}",
    "get",
    "candidateCollectionsRetrieve",
  ],
  [
    "/services/data/v65.0/composite/sobjects/{object}",
    "post",
    "candidateCollectionsRetrievePost",
  ],
  [
    "/services/data/v65.0/composite/sobjects/Account/Compat_Key__c",
    "patch",
    "candidateCollectionsUpsertAccount",
  ],
  ["/services/data/v65.0/query", "get", "candidateQuery"],
  ["/services/data/v65.0/query/{locator}", "get", "candidateQueryMore"],
  ["/services/data/v65.0/openapi.yaml", "get", "candidateOpenAPI"],
];
