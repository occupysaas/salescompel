import test from "node:test";
import assert from "node:assert/strict";
import { deflateRawSync } from "node:zlib";
import {
  EXCEPTION,
  MEMBERS,
  ROLLED_BACK,
  ROLLED_BACK_MESSAGE,
  RULES,
  bulkError,
  checkBulkJob,
  checkCollectionsAllOrNone,
  checkRestRefusal,
  expectedErrors,
  retrievedRules,
  rulesObjectXml,
  validationRuleSteps,
  wireMessage,
  xmlDecode,
  zipEntry,
} from "../src/candidate-validation-rules-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import { storedZip } from "../src/metadata-zip.ts";

const [phone, title] = RULES as [(typeof RULES)[0], (typeof RULES)[0]];
const escaped = "Phone is &lt;b&gt;required&lt;/b&gt; &amp; &quot;P62&quot;";

test("validation-rules/enforced is required oauth coverage after the metadata steps", () => {
  assert.deepEqual(validationRuleSteps, ["validation-rules/enforced"]);
  const at = metadataFlowSteps.indexOf("validation-rules/enforced");
  assert.equal(metadataFlowSteps[at - 1], "metadata/python-record-type");
  assert.ok(requiredCoverage.oauth.includes("validation-rules/enforced"));
  assert.deepEqual(MEMBERS, [
    "Contact.Compat_P62_Phone",
    "Contact.Compat_P62_Title",
  ]);
});

test("wire messages escape the observed four characters only", () => {
  assert.equal(wireMessage(phone.message), escaped);
  assert.equal(wireMessage("it's 'fine'"), "it's 'fine'");
  assert.equal(
    xmlDecode("&lt;b&gt; &amp; &quot;x&quot; &apos;&#39;&#x22;"),
    `<b> & "x" ''"`,
  );
});

test("REST refusal accepts the D62-01 body, field rule first", () => {
  const body = [
    { message: escaped, errorCode: EXCEPTION, fields: ["Phone"] },
    { message: "Title is required (top).", errorCode: EXCEPTION, fields: [] },
  ];
  assert.deepEqual(expectedErrors([title, phone]), body);
  checkRestRefusal({ status: 400, json: body }, [title, phone]);
  assert.throws(() =>
    checkRestRefusal({ status: 201, json: body }, [phone, title]),
  );
  assert.throws(() =>
    checkRestRefusal({ status: 400, json: [body[1], body[0]] }, [phone, title]),
  );
  const raw = [{ ...body[0], message: phone.message }, body[1]];
  assert.throws(() =>
    checkRestRefusal({ status: 400, json: raw }, [phone, title]),
  );
  const noFields = [
    body[0],
    { message: body[1]!.message, errorCode: EXCEPTION },
  ];
  assert.throws(() =>
    checkRestRefusal({ status: 400, json: noFields }, [phone, title]),
  );
});

test("Collections allOrNone rolls back passing rows and keeps rule errors", () => {
  const json = [
    {
      success: false,
      errors: [
        { statusCode: ROLLED_BACK, message: ROLLED_BACK_MESSAGE, fields: [] },
      ],
    },
    {
      success: false,
      errors: [{ statusCode: EXCEPTION, message: escaped, fields: ["Phone"] }],
    },
  ];
  checkCollectionsAllOrNone({ status: 200, json }, [null, [phone]]);
  assert.throws(() =>
    checkCollectionsAllOrNone({ status: 400, json }, [null, [phone]]),
  );
  const saved = [
    { id: "003000000000001AAA", success: true, errors: [] },
    json[1],
  ];
  assert.throws(() =>
    checkCollectionsAllOrNone({ status: 200, json: saved }, [null, [phone]]),
  );
  const wrongKey = [
    json[0],
    {
      success: false,
      errors: [{ errorCode: EXCEPTION, message: escaped, fields: ["Phone"] }],
    },
  ];
  assert.throws(() =>
    checkCollectionsAllOrNone({ status: 200, json: wrongKey }, [null, [phone]]),
  );
});

test("Bulk sf__Error joins every error with nothing between (D62-12)", () => {
  assert.equal(bulkError([phone]), `${EXCEPTION}:${escaped}:Phone --`);
  assert.equal(
    bulkError([title, phone]),
    `${EXCEPTION}:${escaped}:Phone --${EXCEPTION}:Title is required (top).:--`,
  );
  const job = {
    state: "JobComplete",
    numberRecordsProcessed: 3,
    numberRecordsFailed: 2,
  };
  const rows = [
    { sf__Id: "", sf__Error: bulkError([phone]), LastName: "A" },
    { sf__Id: "", sf__Error: bulkError([phone, title]), LastName: "B" },
  ];
  const expected = [
    { lastName: "A", failing: [phone] },
    { lastName: "B", failing: [phone, title] },
  ];
  checkBulkJob(job, rows, expected, 3);
  assert.throws(() =>
    checkBulkJob({ ...job, state: "Failed" }, rows, expected, 3),
  );
  assert.throws(() =>
    checkBulkJob({ ...job, numberRecordsFailed: 1 }, rows, expected, 3),
  );
  assert.throws(() => checkBulkJob(job, [rows[1]!, rows[0]!], expected, 3));
});

test("the deployed object file round-trips through the retrieve reader", () => {
  const xml = rulesObjectXml(RULES);
  assert.ok(
    xml.includes(
      '<errorMessage>Phone is &lt;b&gt;required&lt;/b&gt; &amp; "P62"</errorMessage>',
    ),
  );
  assert.ok(!xml.includes("<errorDisplayField></errorDisplayField>"));
  const back = retrievedRules(xml);
  assert.deepEqual(Object.keys(back), ["Compat_P62_Phone", "Compat_P62_Title"]);
  assert.equal(back.Compat_P62_Phone!.errorMessage, phone.message);
  assert.equal(back.Compat_P62_Phone!.errorConditionFormula, phone.formula);
  assert.equal(back.Compat_P62_Title!.errorDisplayField, undefined);
  assert.deepEqual(Object.keys(back.Compat_P62_Title!), [
    "fullName",
    "active",
    "errorConditionFormula",
    "errorMessage",
  ]);
  assert.deepEqual(
    retrievedRules('<CustomObject xmlns="x"><label>C</label></CustomObject>'),
    {},
  );
});

test("zip entries are read stored or deflated, and absent ones are undefined", () => {
  const zip = storedZip({
    "package.xml": "<a/>",
    "objects/Contact.object": "<b>é</b>",
  });
  assert.equal(zipEntry(zip, "objects/Contact.object"), "<b>é</b>");
  assert.equal(zipEntry(zip, "objects/Account.object"), undefined);
  // Turn the second entry into a deflated one: same layout, method 8.
  const text = Buffer.from("<CustomObject>deflated</CustomObject>");
  const packed = deflateRawSync(text);
  const deflated = storedZip({ "x.object": packed });
  deflated.writeUInt16LE(8, 8); // local header method
  const end = deflated.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  const central = deflated.readUInt32LE(end + 16);
  deflated.writeUInt16LE(8, central + 10);
  assert.equal(zipEntry(deflated, "x.object"), text.toString());
});
