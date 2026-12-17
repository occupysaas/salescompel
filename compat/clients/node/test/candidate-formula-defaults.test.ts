import test from "node:test";
import assert from "node:assert/strict";
import {
  FIELDS,
  FIELD_MEMBERS,
  MEMBERS,
  PREFIX,
  REFUSED,
  RULE,
  RULE_MEMBERS,
  checkDefaultValues,
  defaultsObjectXml,
  defaultsZip,
  expectedRows,
  formulaDefaultSteps,
} from "../src/candidate-formula-defaults.ts";
import { laterOauthSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import { zipEntry } from "../src/candidate-validation-rules-steps.ts";
import { packageXml } from "../src/metadata-zip.ts";

test("formula/default-values is required oauth coverage after the formula field step", () => {
  assert.deepEqual(formulaDefaultSteps, ["formula/default-values"]);
  const at = laterOauthSteps.indexOf("formula/default-values");
  assert.equal(laterOauthSteps[at - 1], "formula/jsforce-formula-field");
  const required = requiredCoverage.oauth;
  const index = required.indexOf("formula/default-values");
  assert.equal(required[index - 1], "formula/jsforce-formula-field");
});

test("the package deploys both fields and the rule on Account", () => {
  assert.deepEqual(FIELD_MEMBERS, [
    "Account.Compat_P64_Num__c",
    "Account.Compat_P64_Text__c",
  ]);
  assert.deepEqual(RULE_MEMBERS, ["Account.Compat_P64_Regex"]);
  assert.deepEqual(MEMBERS, {
    CustomField: FIELD_MEMBERS,
    ValidationRule: RULE_MEMBERS,
  });
  const zip = defaultsZip();
  assert.equal(zipEntry(zip, "package.xml"), packageXml(MEMBERS));
  assert.equal(zipEntry(zip, "objects/Account.object"), defaultsObjectXml());
});

test("the object file holds both defaults and the rule, XML-escaped", () => {
  const xml = defaultsObjectXml();
  assert.ok(
    xml.includes(
      "<fields><fullName>Compat_P64_Num__c</fullName><label>P64 Num</label>" +
        "<type>Number</type><precision>18</precision><scale>0</scale>" +
        "<defaultValue>40 + 2</defaultValue></fields>",
    ),
  );
  assert.ok(
    xml.includes(
      "<fields><fullName>Compat_P64_Text__c</fullName><label>P64 Text</label>" +
        "<type>Text</type><length>80</length>" +
        '<defaultValue>"p64 " &amp; $User.Id</defaultValue></fields>',
    ),
  );
  assert.ok(
    xml.includes(
      "<validationRules><fullName>Compat_P64_Regex</fullName><active>true</active>" +
        '<errorConditionFormula>AND(BEGINS(Name, "P64 Accept"), ' +
        'NOT(REGEX(Name, "P64 Accept [a-z]+")))</errorConditionFormula>' +
        "<errorDisplayField>Name</errorDisplayField>",
    ),
  );
  assert.ok(!xml.includes(" & "), "no raw ampersand");
  assert.deepEqual(
    FIELDS.map((f) => f.formula),
    ["40 + 2", '"p64 " & $User.Id'],
  );
  assert.ok(RULE.formula.includes(PREFIX));
});

test("the REGEX rule's names: the created ones pass, the refused one fails", () => {
  const pattern = /^P64 Accept [a-z]+$/;
  for (const [name] of expectedRows("p64 x"))
    assert.match(name as string, pattern);
  assert.doesNotMatch(REFUSED, pattern);
  assert.ok(REFUSED.startsWith(PREFIX));
});

test("defaultValues and the stored rows: omitted gets the default, null keeps null", () => {
  const text = checkDefaultValues({
    defaultValues: { Compat_P64_Num__c: 42, Compat_P64_Text__c: "p64 005x" },
  });
  assert.equal(text, "p64 005x");
  assert.deepEqual(expectedRows(text), [
    ["P64 Accept jsforce", 42, "p64 005x"],
    ["P64 Accept nulled", null, "p64 005x"],
    ["P64 Accept python", 42, "p64 005x"],
  ]);
  assert.throws(() => checkDefaultValues({}));
  assert.throws(() =>
    checkDefaultValues({
      defaultValues: { Compat_P64_Num__c: "42", Compat_P64_Text__c: "p64 a" },
    }),
  );
  assert.throws(() =>
    checkDefaultValues({
      defaultValues: { Compat_P64_Num__c: 42, Compat_P64_Text__c: "p64 " },
    }),
  );
  assert.throws(() =>
    checkDefaultValues({ defaultValues: { Compat_P64_Num__c: 42 } }),
  );
});
