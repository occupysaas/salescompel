import { readFile } from "node:fs/promises";
import { parseAllDocuments } from "yaml";
import { ROOT } from "./versions.ts";
import { validateOpenApi } from "./openapi.ts";

import { candidateOperations } from "./candidate-openapi-operations.ts";
import {
  limitPolicy,
  throttleResponsesPolicy,
} from "./candidate-openapi-limits.ts";
import {
  compatibilityPaths,
  operationPolicy,
} from "./candidate-openapi-shell.ts";
export { candidateOperations } from "./candidate-openapi-operations.ts";

export async function validateCandidateOpenAPI(
  document: unknown,
  sourceUrls: ReadonlySet<string>,
): Promise<void> {
  try {
    await validateOpenApi(document as Record<string, any>);
    const d = document as {
      openapi?: unknown;
      jsonSchemaDialect?: unknown;
      servers?: unknown;
      security?: unknown;
      components?: {
        securitySchemes?: {
          bearerAuth?: { type?: unknown; scheme?: unknown };
          oauth2?: {
            type?: unknown;
            flows?: {
              authorizationCode?: {
                authorizationUrl?: unknown;
                tokenUrl?: unknown;
              };
              clientCredentials?: { tokenUrl?: unknown };
            };
          };
        };
        schemas?: Record<string, any>;
        responses?: Record<string, any>;
      };
      paths?: Record<string, any>;
    };
    if (
      d.openapi !== "3.2.1" ||
      d.jsonSchemaDialect !== "https://json-schema.org/draft/2020-12/schema" ||
      JSON.stringify(d.servers) !== JSON.stringify([{ url: "/" }]) ||
      JSON.stringify(d.security) !== JSON.stringify([{ bearerAuth: [] }]) ||
      d.components?.securitySchemes?.bearerAuth?.type !== "http" ||
      d.components?.securitySchemes?.bearerAuth?.scheme !== "bearer"
    )
      throw 0;
    const oauth = d.components?.securitySchemes?.oauth2;
    if (
      oauth?.type !== "oauth2" ||
      oauth.flows?.authorizationCode?.authorizationUrl !==
        "/services/oauth2/authorize" ||
      oauth.flows.authorizationCode.tokenUrl !== "/services/oauth2/token" ||
      oauth.flows?.clientCredentials?.tokenUrl !== "/services/oauth2/token"
    )
      throw 0;
    compatibilityPaths(d.paths ?? {});
    const actual: string[] = [];
    for (const [path, item] of Object.entries(d.paths ?? {})) {
      for (const [method, op] of Object.entries(item as Record<string, any>)) {
        if (method === "x-candidate-extension") continue;
        const operation = op as Record<string, any>;
        const expected = candidateOperations.find(
          ([p, m]) => p === path && m === method,
        );
        if (!expected || operation.operationId !== expected[2]) throw 0;
        operationPolicy(path, operation, sourceUrls);
        const responses = operation.responses as Record<string, any>;
        limitPolicy(path, responses);
        const statuses = Object.keys(responses);
        if (
          statuses.some(
            (s) =>
              ![
                ...expected[3],
                "400",
                "401",
                "403",
                "404",
                "405",
                "500",
                // Conditional requests (D30-22, D30-23).
                "304",
                "412",
                // Limits (D48-04, D48-07); limitPolicy says where.
                "429",
                "503",
              ].includes(s),
          ) ||
          expected[3].some((s) => !statuses.includes(s))
        )
          throw 0;
        if (
          (responses["204"] as Record<string, any> | undefined)?.content !==
          undefined
        )
          throw 0;
        actual.push(path + " " + method);
      }
    }
    if (actual.length !== candidateOperations.length) throw 0;
    throttleResponsesPolicy(d.components?.responses ?? {}, d.paths ?? {});
    const compositeEmptyHeaders = d.components?.schemas?.CompositeEmptyHeaders;
    function schemas(s: unknown): void {
      if (
        !s ||
        typeof s !== "object" ||
        Array.isArray(s) ||
        !Object.keys(s).length
      )
        throw 0;
      const node = s as Record<string, any>;
      const types = Array.isArray(node.type) ? node.type : [node.type];
      if (
        types.includes("object") &&
        (!node.properties ||
          (!Object.keys(node.properties as object).length &&
            !node.patternProperties &&
            (node !== compositeEmptyHeaders || node.maxProperties !== 0)) ||
          node.additionalProperties !== false)
      )
        throw 0;
      if (
        node.$ref &&
        !(node.$ref as string).startsWith("#/components/schemas/")
      )
        throw 0;
      for (const child of Object.values(
        (node.properties as Record<string, any>) ?? {},
      ))
        schemas(child);
      for (const child of Object.values(
        (node.patternProperties as Record<string, any>) ?? {},
      ))
        schemas(child);
      if (node.items) schemas(node.items);
      for (const key of ["oneOf", "anyOf", "allOf"])
        for (const child of (node[key] as unknown[]) ?? []) schemas(child);
    }
    for (const schema of Object.values(d.components?.schemas ?? {}))
      schemas(schema);
  } catch {
    throw new Error("candidate-openapi-contract");
  }
}

export async function loadCandidateOpenAPI(): Promise<unknown> {
  try {
    const documents = parseAllDocuments(
      await readFile(ROOT + "/api/candidate-openapi.yaml", "utf8"),
      { uniqueKeys: true, logLevel: "silent" },
    );
    if (documents.length !== 1 || documents[0].errors.length) throw 0;
    const d = documents[0].toJS({ maxAliasCount: 50 });
    const registry = parseAllDocuments(
      await readFile(ROOT + "/docs/compat/sources.yaml", "utf8"),
    )[0].toJS();
    await validateCandidateOpenAPI(
      d,
      new Set(
        registry.sources.flatMap((s: { id: string; url: string }) => [
          s.url,
          s.id,
        ]),
      ),
    );
    return d;
  } catch {
    throw new Error("candidate-openapi-contract");
  }
}
