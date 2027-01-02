// Plan 98: what the unit tests of the outbound message steps compare with, and a
// small model of the candidate, its worker and the listener.
import assert from "node:assert/strict";
import type { Row } from "../../src/candidate-bulk-support.ts";
import { zipEntry } from "../../src/candidate-validation-rules-steps.ts";
import {
  DELIVERIES,
  MESSAGES,
  type MessageClient,
} from "../../src/candidate-outbound-message-steps.ts";
import {
  FIELDS,
  WORKFLOW_PATH,
  messageRun,
  readWsdl,
  type Answer,
  type Exchange,
  type Received,
} from "../../src/candidate-outbound-message-support.ts";
import { storedZip } from "../../src/metadata-zip.ts";

export const RUN = messageRun("abc123");
export const USER = "p98-unit@example.invalid";
export const ENDPOINT = "http://127.0.0.1:40198" + RUN.path;
export const id = (prefix: string) => prefix + "0".repeat(12) + "AAA";
export const MESSAGE = id("04k");
export const DELIVERY = id("04l");
export const RECORD = id("006");
export const NAME = RUN.prefix + " paper & ink";
const VALUES = {
  Id: RECORD,
  Name: NAME,
  CloseDate: "2030-01-01",
  Amount: "1250.5",
};
export const WANT = { path: RUN.path, message: MESSAGE, values: VALUES };
export const TOP = [
  "OrganizationId",
  "ActionId",
  "SessionId",
  "EnterpriseUrl",
  "PartnerUrl",
  "Notification",
];

const sequence = (names: string[]) => {
  const declared = names.map((n) => `<xsd:element name="${n}" type="x"/>`);
  return `<xsd:sequence>${declared.join("\n  ")}</xsd:sequence>`;
};

/** A WSDL with the structure of the candidate's. */
export function wsdlText(endpoint = ENDPOINT, fields = FIELDS.slice(1)) {
  return [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<definitions xmlns="urn:w"\n  xmlns:xsd="urn:x"><types>',
    '<xsd:schema><xsd:simpleType name="ID"/></xsd:schema>',
    `<xsd:schema><xsd:complexType name="sObject">${sequence(["Id"])}</xsd:complexType>`,
    '<xsd:complexType name="Opportunity"><xsd:complexContent><xsd:extension base="ens:sObject">',
    sequence(fields),
    "</xsd:extension></xsd:complexContent></xsd:complexType></xsd:schema>",
    `<xsd:schema><xsd:element name="notifications"><xsd:complexType>${sequence(TOP)}</xsd:complexType></xsd:element>`,
    `<xsd:complexType name="OpportunityNotification">${sequence(["Id", "sObject"])}</xsd:complexType>`,
    '<xsd:element name="notificationsResponse"/></xsd:schema></types>',
    '<message name="notificationsRequest"/><service name="S"><port name="P">',
    `<soap:address location="${endpoint}"/></port></service></definitions>`,
  ].join("\n");
}
export const SHAPE = readWsdl(wsdlText());

export const BODY = [
  '<?xml version="1.0" encoding="UTF-8"?>\n<soapenv:Envelope xmlns:soapenv="urn:s"><soapenv:Body><notifications xmlns="urn:o">',
  `<OrganizationId>${id("00D")}</OrganizationId><ActionId>${MESSAGE}</ActionId><SessionId xsi:nil="true"/>`,
  "<EnterpriseUrl>https://crm.example.com/c</EnterpriseUrl><PartnerUrl>https://crm.example.com/u</PartnerUrl>",
  `<Notification><Id>${DELIVERY}</Id><sObject xmlns:sf="urn:e" xsi:type="sf:Opportunity">`,
  `<sf:Id>${RECORD}</sf:Id><sf:Name>${NAME.replace("&", "&amp;")}</sf:Name>`,
  "<sf:CloseDate>2030-01-01</sf:CloseDate><sf:Amount>1250.5</sf:Amount>",
  "</sObject></Notification></notifications></soapenv:Body></soapenv:Envelope>",
].join("");
export const REQUEST: Received = {
  method: "POST",
  path: RUN.path,
  contentType: "text/xml; charset=utf-8",
  action: '""',
  body: BODY,
};

export const answer = (status: number, json?: unknown): Answer => ({
  status,
  text: JSON.stringify(json) ?? "",
  json,
  headers: new Headers(),
});
export const wsdlAnswer = (text = wsdlText()): Answer => ({
  status: 200,
  text,
  headers: new Headers({
    "Content-Type": "text/xml; charset=UTF-8",
    "Content-Disposition": `attachment; filename="${RUN.message}.wsdl"`,
  }),
});

export const WARNING = {
  problemType: "Warning",
  problem: `Outbound message ${RUN.message}: The endpoint uses http (outbound-plain-http)`,
};
export const deployed = (...problems: Row[]) => ({
  success: true,
  details: { componentSuccesses: [{ fullName: "Opportunity" }, ...problems] },
});

export const LISTED = {
  id: MESSAGE,
  object: "Opportunity",
  name: RUN.message,
  endpoint: ENDPOINT,
  user: USER,
  sending: true,
  runs: true,
  waiting: 0,
  failed: 0,
};
export const DETAIL = {
  ...LISTED,
  fields: FIELDS,
  problems: [],
  rules: [{ id: "r1", name: RUN.rule, active: true }],
};
export const AT = "2030-01-01T10:00:00.5Z";
export const WAITING = {
  id: DELIVERY,
  messageId: MESSAGE,
  recordId: RECORD,
  state: "pending",
  attempts: 1,
  dueAt: "2030-01-01T10:01:00.5Z",
  updatedAt: AT,
  lastError: "ack",
  lastStatus: 200,
};

/** A small model of the candidate, its worker and the listener. */
export function fakeCandidate(change: Partial<MessageClient> = {}) {
  const log: string[] = [];
  const seen: Received[] = [];
  const state = { there: false, sending: false, file: "" };
  let delivery: Row | undefined;
  const work = () => {
    if (!delivery || !state.sending || delivery.state !== "pending") return;
    if (delivery.dueAt !== delivery.updatedAt) return;
    delivery = { ...delivery, state: "sending" };
    seen.push(REQUEST);
  };
  const calls: Exchange = {
    seen: () => [...seen],
    release(reply) {
      log.push("release " + reply.body.includes("<Ack>true</Ack>"));
      const attempts = (delivery?.attempts ?? 0) + 1;
      if (reply.body.includes("<Ack>true</Ack>")) delivery = undefined;
      else delivery = { ...WAITING, attempts };
    },
  };
  const message = () => ({
    ...DETAIL,
    sending: state.sending,
    waiting: delivery ? 1 : 0,
  });
  const client: MessageClient = {
    async deploy(zip) {
      const file = zipEntry(zip, WORKFLOW_PATH)!;
      const active = file.includes("<active>true</active>");
      log.push("deploy " + (active ? "active" : "inactive"));
      if (!state.there) state.sending = true;
      Object.assign(state, { there: true, file });
      return deployed(WARNING);
    },
    async retrieve(types) {
      log.push("retrieve " + JSON.stringify(types));
      return storedZip({ ["unpackaged/" + WORKFLOW_PATH]: state.file });
    },
    async destroy(types) {
      log.push("destroy " + JSON.stringify(types));
      state.there = false;
      delivery = undefined;
    },
    async http(method, path, body) {
      const sent = JSON.stringify(body ?? "");
      if (method !== "GET") log.push(method + " " + sent);
      if (path === MESSAGES)
        return answer(200, { items: state.there ? [message()] : [] });
      const waiting = path === `${DELIVERIES}?state=waiting`;
      if (waiting || path === `${DELIVERIES}?state=failed`)
        return answer(200, { items: waiting && delivery ? [delivery] : [] });
      if (path === `${DELIVERIES}/${DELIVERY}/retry` && delivery) {
        delivery = { ...delivery, dueAt: AT };
        const retried = answer(200, delivery);
        work();
        return retried;
      }
      if (!state.there) return answer(404);
      if (path === `${MESSAGES}/${MESSAGE}/wsdl`) return wsdlAnswer();
      assert.equal(path, `${MESSAGES}/${MESSAGE}`);
      if (method === "PATCH") state.sending = body!.sending;
      work();
      return answer(200, message());
    },
    async create(fields) {
      log.push("create " + JSON.stringify(fields.Name));
      delivery = { ...WAITING, attempts: 0, dueAt: AT };
      work();
      return RECORD;
    },
    async removeRecords(prefix) {
      log.push("remove " + prefix);
    },
    ...change,
  };
  return { client, calls, log };
}
