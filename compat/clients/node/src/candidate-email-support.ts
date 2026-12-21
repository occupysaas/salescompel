// Plan 52 acceptance helpers: the emailSimple action through JSforce, the
// observed result shape (D52-02) and the refusals each input earns.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";

export const API = "/services/data/v65.0";
export const ACTION = API + "/actions/standard/emailSimple";

export type EmailInput = Record<string, unknown>;
export interface ActionResult {
  actionName: string;
  errors: { statusCode: string; message: string; fields: string[] }[] | null;
  isSuccess: boolean;
  [key: string]: unknown;
}

/**
 * Posts inputs with JSforce's requestPost. JSforce throws on HTTP 400, so
 * the result entries are read back from its error: one entry is the raw body
 * in the message (ERROR_HTTP_400), several are its data (MULTIPLE_API_ERRORS).
 */
export async function invoke(
  conn: Connection,
  inputs: EmailInput[],
): Promise<{ status: number; results: ActionResult[] }> {
  try {
    const results = await conn.requestPost<ActionResult[]>(ACTION, { inputs });
    return { status: 200, results };
  } catch (e) {
    const error = e as { errorCode?: string; message: string; data?: unknown };
    if (error.errorCode === "ERROR_HTTP_400")
      return { status: 400, results: JSON.parse(error.message) };
    if (error.errorCode === "MULTIPLE_API_ERRORS")
      return { status: 400, results: error.data as ActionResult[] };
    throw e;
  }
}

/** One result entry as observed (D52-02); errors null on success. */
export function result(failure?: [statusCode: string, message: string]) {
  return {
    actionName: "emailSimple",
    errors: failure
      ? [{ statusCode: failure[0], message: failure[1], fields: [] }]
      : null,
    expectedError: false,
    invocationId: null,
    isSuccess: !failure,
    outcome: null,
    outputValues: null,
    sortOrder: -1,
    version: 1,
  };
}

/** The 20 inputs of the describe, in order, with their maxOccurs (D52-01). */
export const describedInputs: [name: string, type: string, max: number][] = [
  ["emailAddresses", "STRING", 1],
  ["emailAddressesArray", "STRING", 150],
  ["ccRecipientAddressList", "STRING", 1],
  ["ccRecipientAddressCollection", "STRING", 150],
  ["bccRecipientAddressList", "STRING", 1],
  ["bccRecipientAddressCollection", "STRING", 150],
  ["senderType", "STRING", 1],
  ["senderAddress", "STRING", 1],
  ["emailSubject", "STRING", 1],
  ["emailBody", "TEXTAREA", 1],
  ["sendRichBody", "BOOLEAN", 1],
  ["useLineBreaks", "BOOLEAN", 1],
  ["emailTemplateId", "STRING", 1],
  ["attachmentId", "STRING", 1],
  ["attachmentIdCollection", "STRING", 150],
  ["recipientId", "STRING", 1],
  ["relatedRecordId", "ID", 1],
  ["logEmailOnSend", "BOOLEAN", 1],
  ["addThreadingTokenToBody", "BOOLEAN", 1],
  ["addThreadingTokenToSubject", "BOOLEAN", 1],
];

/** Checks the action list and the describe (D52-01). */
export async function assertDescribe(conn: Connection) {
  assert.deepEqual(await conn.request(API + "/actions/standard"), {
    actions: [
      {
        label: "Send Email",
        name: "emailSimple",
        type: "EMAILSIMPLE",
        url: ACTION,
      },
    ],
  });
  const d = await conn.request<{
    label: string;
    name: string;
    type: string;
    category: string;
    standard: boolean;
    outputs: unknown[];
    inputs: {
      name: string;
      type: string;
      maxOccurs: number;
      required: boolean;
    }[];
  }>(ACTION);
  assert.equal(d.label, "Send Email");
  assert.equal(d.name, "emailSimple");
  assert.equal(d.type, "EMAILSIMPLE");
  assert.equal(d.category, "Email");
  assert.equal(d.standard, true);
  assert.deepEqual(d.outputs, []);
  assert.deepEqual(
    d.inputs.map((i) => [i.name, i.type, i.maxOccurs]),
    describedInputs,
  );
  assert.ok(d.inputs.every((i) => i.required === false));
}

const recipientsMissing = "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR";
const subjectMissing =
  "Because you didn't specify an Email Template ID, the Subject parameter is required.";
const bodyMissing =
  "Because you didn't specify an Email Template ID, the Body parameter is required.";
/** A well-formed Account id that names no record. */
export const MISSING_ACCOUNT = "001000000000000AAA";

/**
 * Inputs that each fail before anything is sent (D52-03..07, D52-13 and
 * the SalesCompel refusals), with the result each earns. `base` is a valid
 * send whose subject must never reach the sink.
 */
export function refusedInputs(
  base: { emailAddresses: string; emailSubject: string; emailBody: string },
  ids: { contact: string; lead: string; account: string },
): [EmailInput, [string, string]][] {
  const { emailSubject, emailBody } = base;
  const logged = { ...base, logEmailOnSend: true };
  const notSupported = (what: string): [string, string] => [
    "INVALID_INPUT",
    `Email ${what} aren't supported yet.`,
  ];
  const sender: [string, string] = [
    "INVALID_ARGUMENT_TYPE",
    "Only the CurrentUser sender type is supported.",
  ];
  return [
    [
      { recipientId: ids.contact, emailSubject, emailBody },
      [recipientsMissing, "0 recipients"],
    ],
    [
      { ...base, emailAddresses: "not-an-address" },
      [
        recipientsMissing,
        "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address",
      ],
    ],
    [
      { emailAddresses: base.emailAddresses, emailBody },
      ["REQUIRED_FIELD_MISSING", subjectMissing],
    ],
    [
      { emailAddresses: base.emailAddresses, emailSubject },
      ["REQUIRED_FIELD_MISSING", bodyMissing],
    ],
    [
      { ...base, logEmailOnSend: "true" },
      [
        "INVALID_ARGUMENT_TYPE",
        "Unexpected data type for logEmailOnSend: expected boolean",
      ],
    ],
    [
      { ...base, senderType: "Nobody" },
      ["INVALID_ARGUMENT_TYPE", "Invalid sender type: Nobody"],
    ],
    [{ ...base, senderType: "OrgWideEmailAddress" }, sender],
    [{ ...base, senderType: "DefaultWorkflowUser" }, sender],
    [
      { ...base, emailTemplateId: "00X000000000000AAA" },
      [
        "REQUIRED_FIELD_MISSING",
        "Because you specified an Email Template ID, the Recipient ID parameter is required.",
      ],
    ],
    [
      { ...base, attachmentId: "069000000000000AAA" },
      ["INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"],
    ],
    [
      { ...base, attachmentIdCollection: ["069000000000000AAA"] },
      ["INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"],
    ],
    [
      { ...base, addThreadingTokenToSubject: true },
      notSupported("threading tokens"),
    ],
    [
      { ...base, addThreadingTokenToBody: true },
      notSupported("threading tokens"),
    ],
    [
      { ...logged, recipientId: ids.lead, relatedRecordId: ids.account },
      [
        "UNKNOWN_EXCEPTION",
        "WhatId is not available with saveAsActivity for sending emails to Leads.",
      ],
    ],
    [
      { ...logged, relatedRecordId: ids.contact },
      [
        "UNKNOWN_EXCEPTION",
        "SaveAsActivity is not allowed with whatId that is not supported as a task whatId.",
      ],
    ],
    [
      { ...logged, relatedRecordId: MISSING_ACCOUNT },
      ["INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"],
    ],
  ];
}

/** The tenant's SingleEmail limit (D52-17) and the UTC day it was read on. */
export async function singleEmail(conn: Connection) {
  const limits = await conn.request<{
    SingleEmail: { Max: number; Remaining: number };
  }>(API + "/limits");
  return {
    ...limits.SingleEmail,
    day: new Date().toISOString().slice(0, 10),
  };
}
