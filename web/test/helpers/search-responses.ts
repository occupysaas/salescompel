interface QueryResponse {
  url(): string;
  request(): { method(): string };
}
function query(response: QueryResponse, endpoint: string): string | undefined {
  const url = new URL(response.url());
  if (response.request().method() !== 'GET' || !url.pathname.endsWith(`/${endpoint}`)) return;
  return url.searchParams.get('q') ?? undefined;
}
export function isSearchResponse(response: QueryResponse, term: string): boolean {
  return query(response, 'parameterizedSearch') === term;
}
export function isViewedRecordResponse(response: QueryResponse, ids: string[]): boolean {
  const text = query(response, 'query');
  return text !== undefined && /\bFOR\s+VIEW\b/i.test(text) && /\bFROM\s+Account\b/i.test(text)
    && ids.some(id => text.includes(`'${id}'`));
}
