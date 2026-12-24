import { expect, type Page } from "@playwright/test";
import { createBrowserFixture } from "./helpers/candidate-fixtures";
import { test, signIn, save, messagesFor, type Login } from "./helpers/app-session";
import { chooseLanguage } from './helpers/header';

// Fixtures come from the field-types acceptance gate: object "Typed items"
// (auto-number Name TI-{0000}) with one field per active type and a stored
// Formula "Score formula" (stored, not enforced).
async function open(page: Page, user: Login) {
  await signIn(page, user, `#/o/${process.env.CANDIDATE_FIELD_TYPES_OBJECT}`);
}

test("connected/field-types-edit", async ({ page, request, users }) => {
  if (!process.env.CANDIDATE_FIELD_TYPES_OBJECT)
    throw new Error("field-types fixture required");
  await open(page, users.admin);
  await page.getByRole("link", { name: "New record", exact: true }).click();
  await page.getByLabel("Quantity", { exact: true }).fill("1e3");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  // Native validity blocks the request; the editor stays open.
  await expect(page.getByLabel("Quantity", { exact: true })).toBeVisible();
  await page
    .getByLabel("Quantity", { exact: true })
    .fill("1234567890123456.79");
  await page.getByLabel("Amount", { exact: true }).fill("1234.5");
  await page.getByLabel("Score", { exact: true }).fill("12.5");
  await page.getByLabel("Due", { exact: true }).fill("2026-11-11");
  await page.getByLabel("Starts", { exact: true }).fill("2026-03-09T04:30");
  await page.getByLabel("Done", { exact: true }).check();
  await page.getByLabel("Stage", { exact: true }).selectOption("Closed");
  const tags = page.getByRole("group", { name: "Tags" });
  await tags.getByLabel("C", { exact: true }).check();
  await tags.getByLabel("A", { exact: true }).check();
  await page.getByLabel("Contact email", { exact: true }).fill("a@b.co");
  await page.getByLabel("Site", { exact: true }).fill("javascript:alert(1)");
  await page.getByLabel("Notes", { exact: true }).fill("line one\nline two");
  await page.getByLabel('Phone', { exact: true }).fill('+1 555 0100');
  await page.getByLabel('Code', { exact: true }).fill('browser code');
  await page.getByLabel('Summary', { exact: true }).fill('Short summary');
  const { id: parent } = await (await createBrowserFixture(request, 'Account', { Name: `p36-typed-parent-${process.env.CANDIDATE_RUN_ID}` })).json();
  await page.getByLabel('Parent', { exact: true }).fill(parent);
  await save(page);
  await expect(page.getByRole('dialog', { name: /^TI-\d{4}$/ })).toBeVisible();
  await expect(page.locator("a[href^='javascript:']")).toHaveCount(0);
  await page.getByRole('dialog', { name: /^TI-\d{4}$/ }).getByRole('link', { name: 'Edit', exact: true }).click();
  await expect(page.getByLabel("Quantity", { exact: true })).toHaveValue(
    "1234567890123456.79",
  );
  await expect(page.getByLabel("Amount", { exact: true })).toHaveValue(
    "1234.5",
  );
  await expect(page.getByLabel("Due", { exact: true })).toHaveValue(
    "2026-11-11",
  );
  await expect(page.getByLabel("Starts", { exact: true })).toHaveValue(
    "2026-03-09T04:30",
  );
  await expect(page.getByLabel("Done", { exact: true })).toBeChecked();
  await expect(page.getByLabel("Stage", { exact: true })).toHaveValue("Closed");
  await expect(tags.getByLabel("A", { exact: true })).toBeChecked();
  await expect(tags.getByLabel("B", { exact: true })).not.toBeChecked();
  await expect(page.getByLabel("Notes", { exact: true })).toHaveValue(
    "line one\nline two",
  );
  await expect(page.locator("output[data-field='Name']")).toHaveText(
    /^TI-\d{4}$/,
  );
  await expect(page.locator("a[href^='javascript:']")).toHaveCount(0);
  await expect(page.getByLabel('Parent', { exact: true })).toHaveValue(parent);
  await expect(page.getByLabel('Phone', { exact: true })).toHaveValue('+1 555 0100');
  await expect(page.getByLabel('Code', { exact: true })).toHaveValue('browser code');
  await expect(page.getByLabel('Summary', { exact: true })).toHaveValue('Short summary');
  await expect(page.getByLabel('Score', { exact: true })).toHaveValue('12.5');
  await expect(page.getByLabel('Contact email', { exact: true })).toHaveValue('a@b.co');
  await expect(tags.getByLabel('C', { exact: true })).toBeChecked();
  await expect(page.locator('output[data-field=Serial__c]')).toHaveText(/^S-\d+$/);
  await page.getByLabel('Code', { exact: true }).fill('edited code');
  await page.getByLabel('Done', { exact: true }).uncheck();
  await save(page);
  await expect(page.locator('main')).toContainText('edited code');
  await expect(page.locator(`a[href="#/r/Account/${parent}"]`)).toBeVisible();
  await page.getByRole('dialog', { name: /^TI-\d{4}$/ }).getByRole('link', { name: 'Edit', exact: true }).click();
  await expect(page.getByLabel('Code', { exact: true })).toHaveValue('edited code');
  await expect(page.getByLabel('Done', { exact: true })).not.toBeChecked();
});

test("connected/field-types-stored", async ({ page, users }) => {
  await open(page, users.admin);
  await page.locator("tbody a").first().click();
  const note = page.getByRole("note");
  await expect(note.getByRole("heading", { name: "Stored, not enforced" })).toBeVisible();
  await expect(note.getByText("Score_Formula__c")).toBeVisible();
  await chooseLanguage(page, 'de');
  await expect(note.getByText(messagesFor('de')['field.storedHint'], { exact: true })).toBeVisible();
  await expect(page.getByLabel("Score formula", { exact: true })).toHaveCount(
    0,
  );
});

test("connected/field-types-locale", async ({ page, users }) => {
  await open(page, users.admin);
  await page.getByRole("link", { name: "New record", exact: true }).click();
  await page.getByLabel("Amount", { exact: true }).fill("1234.5");
  await expect(page.getByTestId("number-preview").first()).toHaveText(
    /^1,234\.50\s?€$|^€1,234\.50$/,
  );
  await page.getByLabel("Language").selectOption("de");
  await expect(page.getByTestId("number-preview").first()).toHaveText(
    /^1\.234,50\s€$/,
  );

  await page.getByLabel("Sprache").selectOption("iw");
  await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
});

// The gate puts a count roll-up "Children" on the typed parent over the typed
// child. Both objects share the fieldTypeNames prefix, so the child's name
// follows from the parent's.
test("connected/rollup-read-only", async ({ page, request, users }) => {
  const object = process.env.CANDIDATE_FIELD_TYPES_PARENT;
  if (!object) throw new Error("field-types roll-up fixture required");
  const child = object.replace(/_Parent__c$/, "_Child__c");
  const name = `p63-typed-parent-${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, object, { Name: name })).json();
  for (const n of [1, 2])
    await createBrowserFixture(request, child, { Name: `p63-typed-child-${n}-${process.env.CANDIDATE_RUN_ID}`, Parent__c: id });
  await signIn(page, users.admin, `#/r/${object}/${id}`);
  const record = page.getByRole("dialog", { name, exact: true });
  // The value may carry the calculating note after it; only the number counts.
  const children = record.locator("dl").filter({ has: page.locator("dt", { hasText: /^Children$/ }) }).locator("dd");
  await expect(children).toHaveText(/^2(\s.*)?$/);
  await record.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page.locator("output[data-field=Children__c]")).toHaveText("2");
  // Shown read-only: no control edits it.
  await expect(page.locator(":is(input, select, textarea)[data-field=Children__c]")).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Children", exact: true })).toHaveCount(0);
  await expect(page.getByRole("spinbutton", { name: "Children", exact: true })).toHaveCount(0);
});
