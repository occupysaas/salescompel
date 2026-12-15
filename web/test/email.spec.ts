import { expect } from '@playwright/test';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { sinkHeader, waitForSinkMessages } from '../../compat/clients/node/src/smtp-sink-messages.ts';

// Plan 52: compose from a Contact, find the logged email in Activity History
// and the message in the run's SMTP sink.
for (const locale of ['en_US', 'iw']) test(`email journey ${locale}`, async ({ page, request, users }) => {
  const sink = process.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR!;
  expect(sink, 'the run sets the SMTP sink directory').toBeTruthy();
  const name = `p52-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  const address = name.toLowerCase().replace(/_/g, '-') + '@example.com';
  const subject = name + ' compose';
  const text = messagesFor(locale);
  const { id: account } = await api(request, 'sobjects/Account', 'POST', { Name: name, OwnerId: users.admin.id });
  const { id: contact } = await api(request, 'sobjects/Contact', 'POST', { LastName: name, Email: address, AccountId: account, OwnerId: users.admin.id });
  const route = '#/r/Contact/' + contact;
  // The logged email outlives its Contact (D52-15), so it is removed first.
  const cleanup = async () => {
    const found = await api(request, 'query?q=' + encodeURIComponent(`SELECT Id FROM EmailMessage WHERE Subject = '${subject}'`));
    for (const { Id } of found.records as { Id: string }[]) await api(request, 'sobjects/EmailMessage/' + Id, 'DELETE');
    await api(request, 'sobjects/Contact/' + contact, 'DELETE');
    await api(request, 'sobjects/Account/' + account, 'DELETE');
  };
  await withReportCleanup(async () => {
    await signIn(page, users.admin, route);
    await page.locator('header select').first().selectOption(locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    // A Contact page has other buttons named like the field; the one that composes sits in Open Activities.
    const open = page.locator('section', { has: page.getByRole('heading', { name: text['activity.open'], exact: true }) });
    await open.getByRole('button', { name: text['activity.email'], exact: true }).click();
    const dialog = page.getByRole('dialog', { name: text['email.title'] });
    await expect(dialog).toBeVisible();
    // A Contact page addresses the person.
    await expect(dialog.getByLabel(text['email.to'], { exact: true })).toHaveValue(address);
    await dialog.getByLabel(text['email.cc'], { exact: true }).fill('p52-browser-cc@example.org');
    await dialog.getByLabel(text['email.subject'], { exact: true }).fill(subject);
    await dialog.getByLabel(text['email.body'], { exact: true }).fill('Sent from the browser journey.');
    await dialog.getByRole('button', { name: text['email.send'], exact: true }).click();
    // The dialog closes once the mail is sent and logged; if it stays, its alert says why.
    await expect.poll(async () => (await dialog.isVisible())
      ? (await dialog.getByRole('alert').allTextContents()).join(' ').trim() || 'still sending'
      : 'closed', { timeout: 30_000 }).toBe('closed');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    const history = page.getByRole('table', { name: text['activity.history'], exact: true });
    await expect(history.getByRole('link', { name: 'Email: ' + subject, exact: true })).toBeVisible();

    const delivered = await waitForSinkMessages(sink, m => sinkHeader(m, 'Subject') === subject);
    expect(delivered).toHaveLength(1);
    expect(delivered[0]!.to).toEqual([address, 'p52-browser-cc@example.org']);
    expect(delivered[0]!.from).toBe(users.admin.username);
    expect(delivered[0]!.data).toContain('Sent from the browser journey.');
  }, cleanup);
});
