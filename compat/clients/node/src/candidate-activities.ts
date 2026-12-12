import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";

export async function activityFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1],
) {
  const conn = o.admin;
  const tag = "p40-" + c.runId;
  const cleanup: LeadFixtures = [];
  const create = async (object: string, fields: Record<string, unknown>) => {
    const row = await conn.sobject(object).create(fields);
    assert.ok(row.success && row.id);
    cleanup.push([object, row.id]);
    return row.id;
  };
  await withReportCleanup(
    async () => {
      const account = await create("Account", { Name: tag });
      const contact = await create("Contact", { LastName: tag + " contact" });
      const lead = await create("Lead", { Company: tag, LastName: tag });
      const task = await create("Task", {
        Subject: tag,
        WhoId: contact,
        WhatId: account,
      });
      const start = "2027-01-05T10:00:00Z",
        end = "2027-01-05T11:00:00Z";
      await create("Event", {
        Subject: tag,
        WhoId: contact,
        StartDateTime: start,
        EndDateTime: end,
      });
      await create("Note", { ParentId: contact, Title: tag, Body: tag });
      type Name = { Name: string; Type?: string; attributes: { type: string } };
      const result = await conn.query<{ Who: Name; What: Name }>(
        `SELECT Who.Name, What.Name, What.Type FROM Task WHERE Id = '${task}'`,
      );
      assert.equal(result.records.length, 1);
      const { Who, What } = result.records[0]!;
      assert.equal(Who.attributes.type, "Name");
      assert.equal(Who.Name, tag + " contact");
      assert.equal(What.attributes.type, "Name");
      assert.equal(What.Name, tag);
      assert.equal(What.Type, "Account");

      const integrity = "FIELD_INTEGRITY_EXCEPTION";
      const missing = "REQUIRED_FIELD_MISSING";
      const rejects = (
        object: string,
        fields: Record<string, unknown>,
        errorCode: string,
        message: string,
      ) => assert.rejects(create(object, fields), { errorCode, message });
      await rejects(
        "Task",
        { WhoId: lead, WhatId: account },
        integrity,
        "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)",
      );
      await rejects(
        "Task",
        { WhoId: account },
        integrity,
        "Name ID: id value of incorrect type: " + account,
      );
      await rejects(
        "Task",
        { WhatId: lead },
        integrity,
        "Related To ID: id value of incorrect type: " + lead,
      );
      await rejects(
        "Note",
        { ParentId: contact },
        missing,
        "Required fields are missing: [Title]",
      );
      // Read the REST array so both missing-time errors are visible.
      const response = await fetch(
        conn.instanceUrl + "/services/data/v65.0/sobjects/Event",
        {
          method: "POST",
          headers: {
            Authorization: "Bearer " + conn.accessToken,
            "Content-Type": "application/json",
          },
          body: JSON.stringify({ Subject: tag, WhoId: contact }),
        },
      );
      const body = await response.json();
      if (response.ok && body.id) cleanup.push(["Event", body.id]);
      assert.equal(response.status, 400);
      assert.deepEqual(
        body,
        ["DurationInMinutes", "ActivityDateTime"].map((field) => ({
          errorCode: missing,
          message: `Required fields are missing: [${field}]`,
          fields: [field],
        })),
      );
      await rejects(
        "Event",
        { ActivityDateTime: start },
        missing,
        "Required fields are missing: [DurationInMinutes]",
      );
      await rejects(
        "Event",
        { StartDateTime: start, EndDateTime: end, DurationInMinutes: 1 },
        "INVALID_FIELD_FOR_INSERT_UPDATE",
        "Duration and EndDateTime must match.",
      );
      await rejects(
        "Event",
        { StartDateTime: end, EndDateTime: start },
        integrity,
        "Event duration cannot be negative",
      );
      await rejects(
        "Event",
        { StartDateTime: start, EndDateTime: "2027-01-20T10:00:00Z" },
        integrity,
        "An event can't last longer than 14 days.",
      );

      const tasks = conn.sobject("Task");
      assert.equal((await tasks.retrieve(task)).IsClosed, false);
      assert.ok(
        (await tasks.update({ Id: task, Status: "Completed" })).success,
      );
      assert.equal((await tasks.retrieve(task)).IsClosed, true);
      assert.ok((await conn.sobject("Account").destroy(account)).success);
      cleanup.splice(
        cleanup.findIndex(([, id]) => id === account),
        1,
      );
      const deleted = await conn.query<{ Id: string; IsDeleted: boolean }>(
        `SELECT Id, IsDeleted FROM Task WHERE Id = '${task}'`,
        { scanAll: true },
      );
      assert.equal(deleted.records.length, 1);
      assert.equal(deleted.records[0]!.Id, task);
      assert.equal(deleted.records[0]!.IsDeleted, true);
      cleanup.splice(
        cleanup.findIndex(([, id]) => id === task),
        1,
      );
      o.passed("jsforce-activities", "activities");
    },
    () =>
      removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      }),
  );
}
