// Numbers and dates as the home pages show them. Calendar dates have no time zone, so they are read and shown as UTC.
const day = (value: string) => new Date(`${value.length === 7 ? `${value}-01` : value}T00:00:00Z`);
const date = (value: string, locale: string, options: Intl.DateTimeFormatOptions) => {
  const at = day(value);
  return Number.isNaN(at.getTime()) ? value : new Intl.DateTimeFormat(locale, { timeZone: 'UTC', ...options }).format(at);
};
/** An amount; without a known currency, only the number. */
export function money(value: number, currency: string | undefined, locale: string, short = false): string {
  const options: Intl.NumberFormatOptions = short ? { notation: 'compact', maximumFractionDigits: 1 } : { minimumFractionDigits: Number.isInteger(value) ? 0 : 2, maximumFractionDigits: 2 };
  return new Intl.NumberFormat(locale, currency ? { style: 'currency', currency, ...options } : options).format(value);
}
export const count = (value: number, locale: string) => new Intl.NumberFormat(locale).format(value);
export const shortDate = (value: string, locale: string) => date(value, locale, { dateStyle: 'medium' });
/** The month of YYYY-MM. */
export const monthName = (value: string, locale: string) => date(value, locale, { month: 'short', year: '2-digit' });
/** The day a week starts. */
export const weekName = (value: string, locale: string) => date(value, locale, { month: 'short', day: 'numeric' });
