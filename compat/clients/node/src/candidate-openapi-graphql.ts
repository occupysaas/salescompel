// Plan 101 GraphQL API: one read-side endpoint over the uiapi schema.
export const graphqlOperations = [
  ["/services/data/v65.0/graphql", "post", "candidateGraphQL", ["200"]],
] as const;

export function candidateGraphQLSource(path: string, id: string) {
  return graphqlOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
