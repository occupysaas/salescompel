import { parseBody, serializeBody } from "./connected/fields.ts";
import { accessToken, refreshAfterUnauthorized, endSession, SessionError } from "./session.ts";
export class ApiError extends Error {
  status: number;
  code: string;
  fields: string[];
  constructor(status: number, code: string, fields: string[] = []) {
    super(code);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
}
export interface ObjectSummary {
  name: string;
  label: string;
  labelPlural: string;
  createable: boolean;
  queryable: boolean;
}
export interface PicklistValue {
  active: boolean;
  defaultValue: boolean;
  label: string;
  value: string;
}
export interface Field {
  name: string;
  label?: string;
  type: string;
  nillable: boolean;
  defaultedOnCreate?: boolean;
  createable: boolean;
  updateable: boolean;
  length: number;
  precision?: number;
  scale?: number;
  digits?: number;
  picklistValues?: PicklistValue[];
  restrictedPicklist?: boolean;
  referenceTo?: string[];
  relationshipName?: string | null;
  sortable?: boolean;
  autoNumber?: boolean;
  compoundFieldName?: string | null;
  defaultValue?: unknown;
  nameField?: boolean;
}
export interface Description {
  updateable?: boolean;
  deletable?: boolean;
  name: string;
  label?: string;
  labelPlural?: string;
  createable?: boolean;
  fields: Field[];
}
export type RecordData = Record<string, unknown>;
export async function api<T>(
  path: string,
  method = "GET",
  data?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  try {
    let token = await accessToken();
    for (let attempt = 0; attempt < 2; attempt++) {
      const response = await fetch(`/services/data/v65.0/${path}`, {
        method, signal,
        headers: {
          Authorization: `Bearer ${token}`,
          ...(data !== undefined ? { "Content-Type": "application/json" } : {}),
        },
        body: data !== undefined ? serializeBody(data) : undefined,
      });
      if (response.status === 401 && attempt === 0) {
        token = await refreshAfterUnauthorized(token);
        continue;
      }
      if (!response.ok) {
        if (response.status === 401) endSession();
        let code = "REQUEST_FAILED";
        let fields: string[] = [];
        try {
          const errors = await response.json();
          if (typeof errors[0]?.errorCode === "string") code = errors[0].errorCode;
          if (Array.isArray(errors[0]?.fields)) fields = errors[0].fields.filter((f: unknown) => typeof f === "string");
        } catch {}
        throw new ApiError(response.status, code, fields);
      }
      return response.status === 204 ? undefined as T : parseBody(await response.text()) as T;
    }
    throw new ApiError(401, "SESSION_EXPIRED");
  } catch (error) {
    if (error instanceof SessionError) throw new ApiError(401, "SESSION_EXPIRED");
    throw error;
  }
}
