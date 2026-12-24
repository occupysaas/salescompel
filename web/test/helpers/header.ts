import { expect, type Page } from '@playwright/test';
// The header's menus. Events are dispatched, because many tests change these with a record open, whose
// modal covers the header. app.spec.ts works the menus themselves by pointer and keyboard.
async function choose(page: Page, menu: string, item: string) {
  await page.locator(`${menu} > button`).dispatchEvent('click');
  await page.locator(`${menu} ${item}`).dispatchEvent('click');
  await expect(page.locator(`${menu} [role=menu]`)).toHaveCount(0);
}
export const chooseLanguage = (page: Page, code: string) => choose(page, '.p-language', `[data-value="${code}"]`);
export const chooseTheme = (page: Page, theme: string) => choose(page, '.p-user', `[data-value="${theme}"]`);
export async function expectLanguage(page: Page, code: string) {
  await page.locator('.p-language > button').click();
  await expect(page.locator('.p-language [aria-checked=true]')).toHaveAttribute('data-value', code);
  await page.keyboard.press('Escape');
}
export async function signOut(page: Page) {
  await page.locator('.p-user > button').click();
  await page.locator('.p-user .p-sign-out').click();
}
